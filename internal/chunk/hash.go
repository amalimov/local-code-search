package chunk

import (
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"strconv"
)

// ContentHash returns the hex-encoded SHA-256 of text.
func ContentHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return fmt.Sprintf("%x", sum)
}

// PointID returns a deterministic UUID v5 suitable as a Qdrant point ID.
// The input is derived from repositoryID, relative path, symbolType, symbol,
// and start line so that the same unchanged declaration always maps to the
// same ID across runs.
func PointID(repositoryID, relPath, symbolType, symbol string, startLine int) string {
	input := repositoryID + "\x00" + relPath + "\x00" + symbolType + "\x00" + symbol + "\x00" + strconv.Itoa(startLine)
	return uuidV5(input)
}

// uuidV5 produces a UUID v5 (SHA-1, DNS namespace) from an arbitrary string.
func uuidV5(name string) string {
	// DNS namespace UUID bytes
	ns := []byte{
		0x6b, 0xa7, 0xb8, 0x10, 0x9d, 0xad, 0x11, 0xd1,
		0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8,
	}
	h := sha1.New()
	h.Write(ns)
	h.Write([]byte(name))
	b := h.Sum(nil)

	b[6] = (b[6] & 0x0f) | 0x50 // version 5
	b[8] = (b[8] & 0x3f) | 0x80 // variant RFC 4122

	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
