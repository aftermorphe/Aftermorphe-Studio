// Package web embeds the public site and the Studio app into the binary, so
// a deploy is one file with no separate asset hosting.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:site all:studio
var files embed.FS

// Site returns the public website files.
func Site() fs.FS { sub, _ := fs.Sub(files, "site"); return sub }

// Studio returns the Studio app files.
func Studio() fs.FS { sub, _ := fs.Sub(files, "studio"); return sub }
