// Package fsutil holds file-system helpers shared by the diff viewer and merge editor.
package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
)

// WriteFileAtomic replaces name in parent with content through a synced temporary file.
// verify runs after the content is on disk and before the rename, and can veto it.
func WriteFileAtomic(parent *os.Root, name, content string, mode os.FileMode, verify func() error) (os.FileInfo, error) {
	var nonce [12]byte
	rand.Read(nonce[:])
	temporary := ".rift-" + hex.EncodeToString(nonce[:])
	temp, err := parent.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	defer parent.Remove(temporary)
	defer temp.Close()
	if _, err := io.WriteString(temp, content); err != nil {
		return nil, err
	}
	if err := temp.Chmod(mode); err != nil {
		return nil, err
	}
	if err := temp.Sync(); err != nil {
		return nil, err
	}
	info, err := temp.Stat()
	if err != nil {
		return nil, err
	}
	if err := temp.Close(); err != nil {
		return nil, err
	}
	if verify != nil {
		if err := verify(); err != nil {
			return nil, err
		}
	}
	if err := parent.Rename(temporary, name); err != nil {
		return nil, err
	}
	return info, nil
}
