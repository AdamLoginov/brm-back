package handlers

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"project/internal/service"
	"testing"
)

type archiveSample struct{ *bytes.Reader }

func (archiveSample) Close() error { return nil }

func TestAgreementArchiveFormats(t *testing.T) {
	headers := map[string]string{"pdf": "%PDF-1.7", "txt": "Текст", "csv": "a,b", "rtf": "{\\rtf1 }", "jpg": "\xff\xd8\xff", "jpeg": "\xff\xd8\xff", "png": "\x89PNG\r\n\x1a\n", "webp": "RIFF1234WEBP", "rar": "Rar!\x1a\x07", "7z": "7z\xbc\xaf\x27\x1c", "dwg": "AC1032", "dxf": "0\nSECTION\n"}
	for _, ext := range archiveExtensions {
		t.Run(ext, func(t *testing.T) {
			sample := []byte(headers[ext])
			switch ext {
			case "doc", "xls", "ppt":
				dir := os.Getenv("BRM_TEST_OFFICE_SAMPLES")
				if dir == "" {
					t.Skip("Set BRM_TEST_OFFICE_SAMPLES to mscfb/test")
				}
				var err error
				sample, err = os.ReadFile(filepath.Join(dir, "test."+ext))
				if err != nil {
					t.Fatal(err)
				}
			case "zip", "xlsx", "xlsm", "docx", "pptx", "odt", "ods":
				var b bytes.Buffer
				z := zip.NewWriter(&b)
				for _, name := range []string{"[Content_Types].xml", "word/document.xml", "xl/workbook.xml", "ppt/presentation.xml", "mimetype"} {
					w, err := z.Create(name)
					if err != nil {
						t.Fatal(err)
					}
					if name == "mimetype" {
						w.Write([]byte("application/vnd.oasis.opendocument." + map[string]string{"odt": "text", "ods": "spreadsheet"}[ext]))
					}
				}
				z.Close()
				sample = b.Bytes()
			}
			f := archiveSample{bytes.NewReader(sample)}
			if !checkArchiveContent(f, int64(len(sample)), ext) || checkArchiveContent(f, service.MaxStoredFileSize+1, ext) {
				t.Fatal("format or size")
			}
			if checkArchiveContent(archiveSample{bytes.NewReader([]byte("MZ\x00\x00"))}, 4, ext) {
				t.Fatal("executable")
			}
		})
	}
	for _, ext := range []string{"exe", "js", "cmd", "html", "svg", "ps1"} {
		if checkArchiveContent(archiveSample{bytes.NewReader([]byte("text"))}, 4, ext) {
			t.Fatal(ext)
		}
	}
}
