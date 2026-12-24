package integration

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"path"
	"strings"
	"unicode/utf8"
)

// ConversationArchive resolves the media references in an exported chat.
// Nothing from the archive is ever extracted to a local path.
func (f Files) ConversationArchive(data []byte) ([]Message, []string, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	invalid := errors.New("select a ZIP with a single chat transcript and unique attachment names")
	if err != nil || len(z.File) > 501 {
		return nil, nil, invalid
	}
	seen := make(map[string]bool)
	var transcript []Message
	var media []string
	var size uint64
	for _, file := range z.File {
		if file.FileInfo().IsDir() || strings.HasPrefix(file.Name, "__MACOSX/") {
			continue
		}
		if file.UncompressedSize64 > 8<<20 || size+file.UncompressedSize64 > 32<<20 {
			return nil, nil, errors.New("split archive into smaller batches")
		}
		size += file.UncompressedSize64
		name := path.Base(file.Name)
		if !file.Mode().IsRegular() || seen[name] || !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
			return nil, nil, invalid
		}
		seen[name] = true
		if strings.EqualFold(path.Ext(name), ".txt") {
			body, err := archiveBody(file)
			if err != nil {
				return nil, nil, err
			}
			if msgs, err := f.Conversation(body); err == nil {
				if transcript != nil {
					return nil, nil, invalid
				}
				transcript = msgs
				continue
			}
		}
		media = append(media, name)
	}
	if transcript == nil {
		return nil, nil, invalid
	}
	return transcript, media, nil
}

func archiveBody(file *zip.File) ([]byte, error) {
	const limit = 8 << 20
	if file.UncompressedSize64 > limit {
		return nil, errors.New("attachment exceeds 8 MiB")
	}
	r, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("cannot read attachment")
	}
	return data, nil
}

func (f Files) Attachment(data []byte, name string) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, file := range z.File {
		if file.Mode().IsRegular() && !strings.HasPrefix(file.Name, "__MACOSX/") && path.Base(file.Name) == name {
			return archiveBody(file)
		}
	}
	return nil, errors.New("attachment unavailable")
}
