package service

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// Проверяем DOCX до сохранения, оригинал не перепаковываем.
func CheckWordTemplate(data []byte) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	invalid := errors.New("Нужен корректный документ Word в формате DOCX")
	unsafe := errors.New("Удалите из шаблона макросы, вложенные объекты и внешние ссылки")
	if err != nil || len(z.File) > 2500 {
		return invalid
	}
	var document, content bool
	remaining := int64(96 << 20)
	seen := map[string]bool{}
	for _, part := range z.File {
		name := strings.ToLower(part.Name)
		if seen[name] || strings.Contains(name, "..") || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") || part.UncompressedSize64 > uint64(remaining) {
			return invalid
		}
		seen[name] = true
		remaining -= int64(part.UncompressedSize64)
		if strings.Contains(name, "vba") || strings.Contains(name, "activex") || strings.Contains(name, "embeddings/") || strings.HasSuffix(name, ".bin") {
			return unsafe
		}
		if !strings.HasSuffix(name, ".xml") && !strings.HasSuffix(name, ".rels") && !strings.HasSuffix(name, ".svg") {
			continue
		}
		f, err := part.Open()
		if err != nil {
			return invalid
		}
		decoder := xml.NewDecoder(f)
		var instructions strings.Builder
		for {
			token, e := decoder.Token()
			if e == io.EOF {
				break
			}
			if e != nil {
				f.Close()
				return invalid
			}
			switch t := token.(type) {
			case xml.Directive:
				f.Close()
				return unsafe
			case xml.CharData:
				instructions.Write(t)
			case xml.StartElement:
				if name == "word/document.xml" && t.Name.Local == "document" {
					document = true
				}
				switch strings.ToLower(t.Name.Local) {
				case "altchunk", "object", "control", "script", "subdoc":
					f.Close()
					return unsafe
				}
				for _, a := range t.Attr {
					value := strings.ToLower(strings.TrimSpace(a.Value))
					if name == "[content_types].xml" && value == "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml" {
						content = true
					}
					switch strings.ToLower(a.Name.Local) {
					case "targetmode":
						if value != "internal" {
							f.Close()
							return unsafe
						}
					case "target", "href", "src":
						if strings.ContainsAny(value, ":\\") || strings.HasPrefix(value, "//") {
							f.Close()
							return unsafe
						}
					case "instr":
						instructions.WriteString(value)
					}
				}
			}
		}
		f.Close()
		fields := strings.ToUpper(instructions.String())
		for _, word := range []string{"INCLUDETEXT", "INCLUDEPICTURE", "DDEAUTO", "DDE ", "LINK ", "MACROBUTTON"} {
			if strings.Contains(fields, word) {
				return unsafe
			}
		}
	}
	if !document || !content {
		return invalid
	}
	return nil
}
