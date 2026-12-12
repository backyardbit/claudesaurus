package projects

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// An asar archive is how an Electron app packs its files: a header that says where each file
// is, as JSON, and then the files end to end.
//
//	bytes 0-3    4, the size of what follows
//	bytes 4-7    the size of the header from byte 8 on
//	bytes 8-11   the size of the header from byte 12 on
//	bytes 12-15  the length of the JSON
//	bytes 16-    the JSON: {"files": {name: {"files": …} or {"size": n, "offset": "n"}}}
//
// A file's offset counts from the end of the header, which is at 8 plus the number at byte 4.

var errNotInArchive = errors.New("the archive has no such file")

// maxArchiveHeader bounds what is read of a header that is not one.
const maxArchiveHeader = 64 << 20

// readFromAsar reads one file out of an asar archive, by the names of the folders it is in and
// its own.
func readFromAsar(archive string, path []string) ([]byte, error) {
	file, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var sizes [16]byte
	if _, err := io.ReadFull(file, sizes[:]); err != nil {
		return nil, err
	}
	headerSize := int64(binary.LittleEndian.Uint32(sizes[4:8]))
	length := int64(binary.LittleEndian.Uint32(sizes[12:16]))
	if binary.LittleEndian.Uint32(sizes[0:4]) != 4 || length > headerSize || length > maxArchiveHeader {
		return nil, errNotInArchive
	}
	header := make([]byte, length)
	if _, err := io.ReadFull(file, header); err != nil {
		return nil, err
	}
	if !json.Valid(header) {
		return nil, errNotInArchive
	}
	entry, isEntry := jsfmt.AsObject(header)
	for _, name := range path {
		files, isFolder := jsfmt.AsObject(entry["files"])
		if !isEntry || !isFolder {
			return nil, errNotInArchive
		}
		entry, isEntry = jsfmt.AsObject(files[name])
	}
	size, isFile := jsfmt.AsNumber(entry["size"])
	placed, isPlaced := jsfmt.AsString(entry["offset"])
	offset, err := strconv.ParseInt(placed, 10, 64)
	if !isEntry || !isFile || !isPlaced || err != nil || size < 0 || size > maxArchiveHeader {
		// A file marked "unpacked" lies beside the archive and has no offset.
		return nil, errNotInArchive
	}
	content := make([]byte, int64(size))
	if _, err := file.ReadAt(content, 8+headerSize+offset); err != nil {
		return nil, err
	}
	return content, nil
}
