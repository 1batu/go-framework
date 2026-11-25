package config

import (
	"encoding/json/v2"
	"errors"
)

// Filesystems holds file storage's settings: the disks that files are kept
// on, by name.
type Filesystems struct {
	// Default names the disk that storage.From returns, from FILESYSTEM_DISK.
	Default string
	// Disks are the application's disks, by name. FromEnv defines local and
	// public, s3 when AWS_BUCKET is set, and on Laravel Cloud, a disk for
	// each bucket attached to the environment. Add disks of your own:
	//
	//	cfg.Filesystems.Disks["documents"] = config.LocalDisk{Root: "storage/app/documents"}
	Disks map[string]Disk
}

// A Disk is where a named disk keeps its files: a [LocalDisk], an [S3Disk],
// a [CloudDisk], or a [ReadThroughDisk].
type Disk interface {
	disk()
}

// A LocalDisk keeps its files in a directory on the server. Paths can't
// reach outside it.
type LocalDisk struct {
	// Root is the directory that holds the files. A relative root resolves
	// against the application's base path.
	Root string
	// Mount is the URL path that serves the files, such as /storage. Only
	// temporary URLs reach a disk with a mount, unless it's Public. Empty
	// means the disk isn't served at all.
	Mount string
	// Public lets anyone download the files at the mount, and gives the
	// disk public URLs.
	Public bool
}

// An S3Disk keeps its files in a bucket of Amazon S3 or another
// S3-compatible service, such as Cloudflare R2 or MinIO.
type S3Disk struct {
	// Bucket is the bucket's name, from AWS_BUCKET.
	Bucket string
	// Region is the bucket's region, from AWS_DEFAULT_REGION. Empty means the region
	// the AWS SDKs find: AWS_REGION, the AWS profile's region, or the EC2
	// instance's region, and otherwise us-east-1. A disk with an Endpoint
	// never asks the instance metadata service. The disk looks the region
	// up on its first request, and when the metadata service fails to
	// answer, it uses us-east-1 and asks again a minute later.
	Region string
	// Endpoint is the service's URL, from AWS_ENDPOINT, for a service other
	// than Amazon S3. Empty means Amazon S3.
	Endpoint string
	// PathStyle puts the bucket in the URL's path rather than its host,
	// from AWS_USE_PATH_STYLE_ENDPOINT. MinIO needs it.
	PathStyle bool
	// URL is the start of the disk's public URLs, such as a CDN's URL, from
	// AWS_URL. Empty means the bucket's own URL.
	URL string
	// Credentials sign the disk's requests. Without an access key ID and a
	// secret access key, the disk finds credentials as the AWS SDKs do: in
	// the environment, the shared config and credentials files, a web
	// identity token, the ECS container endpoint, and the EC2 instance
	// metadata service. A profile may hold keys, assume a role with
	// role_arn and source_profile, use an aws sso login, or run a
	// credential_process. The disk fetches new temporary credentials a few
	// minutes before they expire, and refreshes an SSO login's token as the
	// AWS command line tool does, writing it back to ~/.aws/sso/cache. When
	// it finds no credentials, the disk's operations fail with an error
	// that lists where it looked, but the application still starts.
	Credentials AWSCredentials
}

// AWSCredentials are the keys that sign requests to AWS, such as to S3,
// SQS, and SES.
type AWSCredentials struct {
	// AccessKeyID is from AWS_ACCESS_KEY_ID.
	AccessKeyID string
	// SecretAccessKey is from AWS_SECRET_ACCESS_KEY.
	SecretAccessKey string
	// SessionToken is from AWS_SESSION_TOKEN, for temporary credentials.
	SessionToken string
}

// A CloudDisk keeps its files in a Laravel Cloud Object Storage bucket.
// On Laravel Cloud, FromEnv adds one for each bucket attached to the
// environment, under the disk name chosen in the dashboard, so you only
// add one yourself to reach a bucket from elsewhere, such as your own
// machine. The disk talks to the bucket's S3-compatible API with path-style
// URLs, and never changes a file's permissions, because a bucket's
// visibility applies to all of its files.
type CloudDisk struct {
	// Bucket is the bucket's name.
	Bucket string
	// Endpoint is the bucket's S3-compatible endpoint, without the bucket's
	// name, such as https://<account>.r2.cloudflarestorage.com.
	Endpoint string
	// Region is the region that requests are signed for. Empty means auto.
	Region string
	// Credentials are the bucket's access key, from the dashboard.
	Credentials AWSCredentials
	// URL is the start of a public bucket's file URLs, such as
	// https://avatars.laravel.cloud. Empty means a private bucket, whose
	// files are only reached through temporary URLs.
	URL string
}

// A ReadThroughDisk reads from a fallback disk while you move files to a
// primary disk. Reads try the primary first, writes go to the primary, and
// deletes remove a file from both.
type ReadThroughDisk struct {
	// Primary names the disk the files are moving to.
	Primary string
	// Fallback names the disk the files are moving from.
	Fallback string
	// Promotion says what a read that finds a file on the fallback does.
	Promotion Promotion
}

// A Promotion says whether a [ReadThroughDisk] copies a file it read from
// its fallback to its primary.
type Promotion int

const (
	// PromoteBestEffort copies the file to the primary, and reports a copy
	// that fails while the read still returns the file. It's the default.
	PromoteBestEffort Promotion = iota
	// PromoteRequired copies the file to the primary, and fails the read
	// when the copy fails.
	PromoteRequired
	// PromoteNever leaves the file on the fallback.
	PromoteNever
)

func (LocalDisk) disk()       {}
func (S3Disk) disk()          {}
func (CloudDisk) disk()       {}
func (ReadThroughDisk) disk() {}

func filesystemsFromEnv(env *Env) Filesystems {
	disks := map[string]Disk{
		"local":  LocalDisk{Root: "storage/app/private", Mount: "/storage/private/local"},
		"public": LocalDisk{Root: "storage/app/public", Mount: "/storage", Public: true},
	}
	if bucket := env.String("AWS_BUCKET", ""); bucket != "" {
		disks["s3"] = S3Disk{
			Bucket:    bucket,
			Region:    env.String("AWS_DEFAULT_REGION", ""),
			Endpoint:  env.String("AWS_ENDPOINT", ""),
			PathStyle: env.Bool("AWS_USE_PATH_STYLE_ENDPOINT", false),
			URL:       env.String("AWS_URL", ""),
			Credentials: AWSCredentials{
				AccessKeyID:     env.String("AWS_ACCESS_KEY_ID", ""),
				SecretAccessKey: env.String("AWS_SECRET_ACCESS_KEY", ""),
				SessionToken:    env.String("AWS_SESSION_TOKEN", ""),
			},
		}
	}

	filesystems := Filesystems{Default: env.String("FILESYSTEM_DISK", "local"), Disks: disks}
	if described := env.String("LARAVEL_CLOUD_DISK_CONFIG", ""); described != "" {
		// The description holds credentials, so the problem doesn't quote it.
		buckets, err := cloudDisksFromJSON(described)
		if err != nil {
			env.record("LARAVEL_CLOUD_DISK_CONFIG", errors.New("config: LARAVEL_CLOUD_DISK_CONFIG isn't Laravel Cloud's JSON description of the environment's buckets"))
		}
		for _, bucket := range buckets {
			if bucket.IsDefault {
				filesystems.Default = bucket.Disk
			}
			disks[bucket.Disk] = CloudDisk{
				Bucket:      bucket.Bucket,
				Endpoint:    bucket.Endpoint,
				Region:      bucket.Region,
				Credentials: AWSCredentials{AccessKeyID: bucket.AccessKeyID, SecretAccessKey: bucket.AccessKeySecret},
				URL:         bucket.URL,
			}
		}
	}

	return filesystems
}

// cloudBucket is one bucket in LARAVEL_CLOUD_DISK_CONFIG.
type cloudBucket struct {
	Disk            string `json:"disk"`
	Bucket          string `json:"bucket"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	AccessKeyID     string `json:"access_key_id"`
	AccessKeySecret string `json:"access_key_secret"`
	URL             string `json:"url"`
	IsDefault       bool   `json:"is_default"`
}

// cloudDisksFromJSON reads Laravel Cloud's description of the buckets
// attached to an environment. A description that's missing a bucket's
// name, endpoint, or keys adds no disks.
func cloudDisksFromJSON(described string) ([]cloudBucket, error) {
	var buckets []cloudBucket
	if err := json.Unmarshal([]byte(described), &buckets); err != nil {
		return nil, err
	}
	for _, bucket := range buckets {
		if bucket.Disk == "" || bucket.Bucket == "" || bucket.Endpoint == "" || bucket.AccessKeyID == "" || bucket.AccessKeySecret == "" {
			return nil, errors.New("a bucket is missing its disk, bucket, endpoint, or keys")
		}
	}

	return buckets, nil
}
