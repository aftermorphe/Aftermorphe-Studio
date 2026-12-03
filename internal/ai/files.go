package ai

import (
	"encoding/base64"
	"fmt"
	"path"
	"strings"
	"unicode/utf8"
)

// File is an attachment for Claude: a brief, a report, a photo.
type File struct {
	Name string
	Type string // MIME type, may be empty
	Data []byte
}

// Limits for attachments in one request.
const (
	MaxFileBytes  = 10 << 20 // per file
	MaxTotalBytes = 20 << 20 // all files together
	maxTextRunes  = 60000    // per text file
)

var imageTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true}

var textExt = map[string]bool{".txt": true, ".md": true, ".markdown": true, ".csv": true, ".tsv": true, ".json": true, ".html": true, ".htm": true, ".xml": true, ".yaml": true, ".yml": true}

// Kind says how Claude will read f: "image", "pdf", "text" or "" (unsupported).
func Kind(f File) string {
	t := strings.ToLower(strings.TrimSpace(strings.Split(f.Type, ";")[0]))
	ext := strings.ToLower(path.Ext(f.Name))
	switch {
	case imageTypes[t]:
		return "image"
	case ext == ".jpg" || ext == ".jpeg":
		return "image"
	case ext == ".png" || ext == ".gif" || ext == ".webp":
		return "image"
	case t == "application/pdf" || ext == ".pdf":
		return "pdf"
	case strings.HasPrefix(t, "text/") || textExt[ext] || t == "application/json":
		return "text"
	}
	return ""
}

func imageType(f File) string {
	t := strings.ToLower(strings.Split(f.Type, ";")[0])
	if imageTypes[t] {
		return t
	}
	switch strings.ToLower(path.Ext(f.Name)) {
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return "image/jpeg"
}

// FileBlocks turns attachments into content blocks. Files Claude can't read
// (Word, Excel, too big) are listed in skipped with a reason.
// File contents are wrapped and labelled as data, not instructions.
func FileBlocks(files []File) (blocks []Block, skipped []string) {
	total := 0
	for _, f := range files {
		name := strings.Map(func(r rune) rune {
			if r == '"' || r == '<' || r == '>' || r < 32 {
				return '_'
			}
			return r
		}, f.Name)
		if name == "" {
			name = "file"
		}
		if len(f.Data) == 0 {
			skipped = append(skipped, name+" (empty)")
			continue
		}
		if len(f.Data) > MaxFileBytes {
			skipped = append(skipped, fmt.Sprintf("%s (over %d MB)", name, MaxFileBytes>>20))
			continue
		}
		if total+len(f.Data) > MaxTotalBytes {
			skipped = append(skipped, name+" (too much attached in total)")
			continue
		}
		switch Kind(f) {
		case "image":
			total += len(f.Data)
			blocks = append(blocks, Text(fmt.Sprintf("Attached image: %s", name)),
				Block{"type": "image", "source": Block{"type": "base64", "media_type": imageType(f), "data": base64.StdEncoding.EncodeToString(f.Data)}})
		case "pdf":
			total += len(f.Data)
			blocks = append(blocks, Block{"type": "document", "title": name,
				"source": Block{"type": "base64", "media_type": "application/pdf", "data": base64.StdEncoding.EncodeToString(f.Data)}})
		case "text":
			if !utf8.Valid(f.Data) {
				skipped = append(skipped, name+" (not plain text)")
				continue
			}
			total += len(f.Data)
			r := []rune(string(f.Data))
			cut := ""
			if len(r) > maxTextRunes {
				r, cut = r[:maxTextRunes], "\n[…cut: file too long]"
			}
			blocks = append(blocks, Text(fmt.Sprintf("<file name=\"%s\">\n%s%s\n</file>", name, string(r), cut)))
		default:
			skipped = append(skipped, name+" (Claude reads PDFs, images and text files; save Word or Excel files as PDF or CSV first)")
		}
	}
	return blocks, skipped
}
