package str

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"time"
)

const (
	letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digits  = "0123456789"
	symbols = `~!#$%^&*()-_.,<>?/\{}[]|:;`
)

// Random returns a random string of n letters and digits, such as a token:
//
//	token := str.Random(40)
//
// It reads crypto/rand, so the string is safe to use as a secret.
func Random(n int) string {
	alphabet := letters + digits
	b := make([]byte, max(n, 0))
	for i := range b {
		b[i] = alphabet[below(len(alphabet))]
	}

	return string(b)
}

// Password returns a random password of n characters, with letters, digits,
// and symbols, and at least one of each when n is 3 or more.
func Password(n int) string {
	pools := []string{letters, digits, symbols}
	shuffle(pools)
	b := make([]byte, 0, max(n, 0))
	for _, pool := range pools[:min(max(n, 0), len(pools))] {
		b = append(b, pool[below(len(pool))])
	}
	all := letters + digits + symbols
	for len(b) < n {
		b = append(b, all[below(len(all))])
	}
	shuffle(b)

	return string(b)
}

// UUID returns a random version 4 UUID, such as
// "1b9d6bcd-bbfd-4b2d-9b5d-ab8dfbbd4bed".
func UUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80

	return formatUUID(b)
}

// UUID7 returns a version 7 UUID: the Unix time in milliseconds, then
// random bits. IDs sort by the millisecond they were made in, so they suit
// a primary key. IDs from one millisecond sort in random order.
func UUID7() string {
	var b [16]byte
	rand.Read(b[6:])
	putMilliseconds(b[:6])
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80

	return formatUUID(b)
}

func formatUUID(b [16]byte) string {
	h := hex.EncodeToString(b[:])

	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// crockford is the alphabet of a ULID, which leaves out I, L, O, and U.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// ULID returns a ULID, such as "01ARZ3NDEKTSV4RRFFQ69G5FAV": the Unix time
// in milliseconds, then random bits, in 26 characters. IDs sort by the
// millisecond they were made in, as text and as bytes. IDs from one
// millisecond sort in random order.
func ULID() string {
	var b [16]byte
	putMilliseconds(b[:6])
	rand.Read(b[6:])

	hi, lo := binary.BigEndian.Uint64(b[:8]), binary.BigEndian.Uint64(b[8:])
	var id [26]byte
	for i := 25; i >= 0; i-- {
		id[i] = crockford[lo&31]
		lo = lo>>5 | hi<<59
		hi >>= 5
	}

	return string(id[:])
}

// putMilliseconds writes the Unix time in milliseconds to b's 6 bytes.
func putMilliseconds(b []byte) {
	var ms [8]byte
	binary.BigEndian.PutUint64(ms[:], uint64(time.Now().UnixMilli()))
	copy(b, ms[2:])
}

// below returns a random number from 0 to n-1, each as likely as the others.
func below(n int) int {
	bound := uint64(n)
	limit := -bound % bound
	var b [8]byte
	for {
		rand.Read(b[:])
		if r := binary.BigEndian.Uint64(b[:]); r >= limit {
			return int(r % bound)
		}
	}
}

// shuffle puts items in a random order.
func shuffle[T any](items []T) {
	for i := len(items) - 1; i > 0; i-- {
		j := below(i + 1)
		items[i], items[j] = items[j], items[i]
	}
}
