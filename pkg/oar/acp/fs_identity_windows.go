//go:build windows

package acp

import "os"

type fileIdentity struct {
	dev uint64
	ino uint64
}

func identityFromFileInfo(info os.FileInfo) (fileIdentity, bool) {
	if info == nil {
		return fileIdentity{}, false
	}
	return fileIdentity{
		dev: uint64(info.Size()),
		ino: uint64(info.ModTime().UnixNano()),
	}, true
}
