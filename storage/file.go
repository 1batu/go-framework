package storage

import (
	"context"
	"io"
	"io/fs"
	"path"
	"time"
)

// Metadata describes a stored file.
type Metadata struct {
	// Size is the file's length in bytes.
	Size int64
	// ContentType comes from the file's name or the storage service, not
	// from its contents, so don't trust it to say what the file holds. It's
	// "" when neither says.
	ContentType string
	// LastModified is when the file last changed, or the zero time when the
	// disk doesn't say.
	LastModified time.Time
}

// A File is a stored file, open for reading. It reads from the disk as you
// read, and Seek moves without reading, so [http.ServeContent] answers
// range requests from it without reading the rest of the file.
type File struct {
	Metadata

	path    string
	content io.ReadSeekCloser
}

// Read reads the file's next bytes.
func (f *File) Read(p []byte) (int, error) {
	return f.content.Read(p)
}

// Seek sets where the next Read starts, as [io.Seeker] describes.
func (f *File) Seek(offset int64, whence int) (int64, error) {
	return f.content.Seek(offset, whence)
}

// Close closes the file.
func (f *File) Close() error {
	return f.content.Close()
}

// Stat describes the file, for the io/fs package.
func (f *File) Stat() (fs.FileInfo, error) {
	return fileInfo{name: path.Base(f.path), metadata: f.Metadata}, nil
}

type fileInfo struct {
	name     string
	metadata Metadata
}

func (info fileInfo) Name() string       { return info.name }
func (info fileInfo) Size() int64        { return info.metadata.Size }
func (info fileInfo) Mode() fs.FileMode  { return 0o444 }
func (info fileInfo) ModTime() time.Time { return info.metadata.LastModified }
func (info fileInfo) IsDir() bool        { return false }
func (info fileInfo) Sys() any           { return nil }

// Open opens a file for the io/fs package, so a disk works wherever an
// [fs.FS] does, such as with [fs.ReadFile] or as a mail attachment's
// source. It opens files, not directories. Its reads have no deadline: in a
// handler, use [Disk.ReadStream] and pass it the request.
func (d *Disk) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) || name == "." {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if d.driver == nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: errUnresolved}
	}
	file, err := d.ReadStream(context.Background(), name)
	if err != nil {
		return nil, err
	}

	return file, nil
}
