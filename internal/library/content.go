package library

import (
	"mime"
	"path"
)

// ContentType is the type a published file is served with, by the extension of its package path. In object
// Storage a blob has no extension, and WebKit plays no audio without a type.
func ContentType(p string) string {
	switch path.Ext(p) {
	case ".m4a":
		return "audio/mp4"
	case ".json":
		return "application/json"
	}
	if t := mime.TypeByExtension(path.Ext(p)); t != "" {
		return t
	}
	return "application/octet-stream"
}
