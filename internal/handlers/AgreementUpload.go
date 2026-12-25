package handlers

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/richardlehane/mscfb"
	"gorm.io/gorm"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"project/internal/models"
	"project/internal/service"
	"strings"
	"unicode/utf8"
)

var archiveExtensions = strings.Fields("pdf doc docx xls xlsx xlsm ppt pptx jpg jpeg png webp txt csv rtf zip rar 7z dwg dxf odt ods")
var errArchiveDuplicate = errors.New("duplicate")

func checkArchiveContent(f multipart.File, size int64, ext string) bool {
	allowed := false
	for _, s := range archiveExtensions {
		if ext == s {
			allowed = true
			break
		}
	}
	if !allowed || size <= 0 || size > service.MaxStoredFileSize {
		return false
	}
	buf := make([]byte, 4096)
	n, _ := f.ReadAt(buf, 0)
	buf = buf[:n]
	head := string(buf)
	prefix := func(s string) bool { return strings.HasPrefix(head, s) }
	switch ext {
	case "pdf":
		return prefix("%PDF-")
	case "jpg", "jpeg":
		return prefix("\xff\xd8\xff")
	case "png":
		return prefix("\x89PNG\r\n\x1a\n")
	case "webp":
		return prefix("RIFF") && n >= 12 && head[8:12] == "WEBP"
	case "rtf":
		return prefix("{\\rtf")
	case "rar":
		return prefix("Rar!\x1a\x07")
	case "7z":
		return prefix("7z\xbc\xaf\x27\x1c")
	case "dwg":
		return prefix("AC10") && n >= 6
	case "dxf":
		return prefix("AutoCAD Binary DXF") || strings.Contains(head, "SECTION") && strings.HasPrefix(strings.TrimSpace(head), "0")
	case "txt", "csv":
		text := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(head, "\ufeff")))
		if prefix("MZ") || prefix("\x7fELF") || strings.HasPrefix(text, "#!") || strings.HasPrefix(text, "@echo") || strings.Contains(text, "<script") || strings.HasPrefix(text, "<?php") || strings.HasPrefix(text, "<!doctype html") {
			return false
		}
		chunk := make([]byte, 32768)
		for offset := int64(0); offset < size; {
			count, _ := f.ReadAt(chunk, offset)
			if count == 0 || bytes.IndexByte(chunk[:count], 0) >= 0 {
				return false
			}
			offset += int64(count)
		}
		return true
	case "doc", "xls", "ppt":
		if !prefix("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1") {
			return false
		}
		compound, err := mscfb.New(f)
		if err != nil {
			return false
		}
		for _, item := range compound.File {
			if item.Name == map[string]string{"doc": "WordDocument", "xls": "Workbook", "ppt": "PowerPoint Document"}[ext] || ext == "xls" && item.Name == "Book" {
				return true
			}
		}
		return false
	}
	if !prefix("PK") {
		return false
	}
	z, err := zip.NewReader(f, size)
	if err != nil {
		return false
	}
	if ext == "zip" {
		return true
	}
	if ext == "odt" || ext == "ods" {
		m, err := z.Open("mimetype")
		if err != nil {
			return false
		}
		defer m.Close()
		b, err := io.ReadAll(io.LimitReader(m, 128))
		return err == nil && string(b) == "application/vnd.oasis.opendocument."+map[string]string{"odt": "text", "ods": "spreadsheet"}[ext]
	}
	part := map[string]string{"docx": "word/document.xml", "xlsx": "xl/workbook.xml", "xlsm": "xl/workbook.xml", "pptx": "ppt/presentation.xml"}[ext]
	var main, types bool
	var total uint64
	for _, entry := range z.File {
		if entry.UncompressedSize64 > 256<<20 {
			return false
		}
		total += entry.UncompressedSize64
		if total > 512<<20 || ext != "xlsm" && strings.HasSuffix(strings.ToLower(entry.Name), "vbaproject.bin") {
			return false
		}
		if entry.Name == part {
			main = true
		}
		if entry.Name == "[Content_Types].xml" {
			types = true
		}
	}
	return main && types
}
func (a archiveSession) upload(w http.ResponseWriter, r *http.Request, id uint) (any, error) {
	r.Body = http.MaxBytesReader(w, r.Body, service.MaxStoredFileSize+(1<<20))
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		return nil, archiveError("Проверьте файл. Максимальный размер — 64 МиБ")
	}
	defer r.MultipartForm.RemoveAll()
	file, h, err := r.FormFile("file")
	if err != nil {
		return nil, archiveError("Выберите файл")
	}
	defer file.Close()
	original := service.SafeOriginalName(h.Filename)
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(original)), ".")
	if !checkArchiveContent(file, h.Size, ext) {
		return nil, archiveError("Формат или содержимое файла не поддерживаются")
	}
	in := archiveRequest{Name: r.PostFormValue("name"), DocumentDate: r.PostFormValue("date"), Comment: strings.TrimSpace(r.PostFormValue("comment"))}
	if utf8.RuneCountInString(in.Comment) > 4000 {
		return nil, invalidArchive
	}
	if id == 0 {
		if raw := r.PostFormValue("category"); raw != "" && raw != "0" {
			in.CategoryID, err = consumableID(raw)
			if err != nil {
				return nil, invalidArchive
			}
		}
		if err = in.validate(); err != nil {
			return nil, err
		}
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, file); err != nil {
		return nil, err
	}
	if _, err = file.Seek(0, 0); err != nil {
		return nil, err
	}
	digest := fmt.Sprintf("%x", hash.Sum(nil))
	archiveLock.Lock()
	defer archiveLock.Unlock()
	batch := new(service.FileStorageBatch)
	defer batch.Close()
	var doc models.AgreementFile
	var response any
	err = a.db.Transaction(func(tx *gorm.DB) error {
		a.db = tx
		if id == 0 {
			if err := a.category(in.CategoryID); err != nil {
				return err
			}
			if r.PostFormValue("separate") != "1" {
				var existing []struct {
					ID, CategoryID uint
					Name, SHA256   string
				}
				if err := a.rows().Select("agreement_files.id,agreement_files.name,agreement_files.category_id,s.sha256").Where("agreement_files.category_id=? OR s.sha256=?", in.CategoryID, digest).Order("v.created_at DESC").Find(&existing).Error; err != nil {
					return err
				}
				for _, other := range existing {
					if other.SHA256 == digest || other.CategoryID == in.CategoryID && strings.EqualFold(in.Name, other.Name) {
						response = map[string]any{"ID": other.ID, "Name": other.Name, "CategoryID": other.CategoryID, "identical": other.SHA256 == digest}
						return errArchiveDuplicate
					}
				}
			}
			doc = models.AgreementFile{AgreementID: a.agreement, CategoryID: in.CategoryID, DocumentDate: in.DocumentDate, Name: in.Name, Comment: in.Comment, AuthorID: a.user, Version: 1}
			if err := tx.Create(&doc).Error; err != nil {
				return err
			}
		} else {
			if err := a.files().First(&doc, id).Error; err != nil {
				return err
			}
			doc.Version++
			if err := tx.Save(&doc).Error; err != nil {
				return err
			}
		}
		stored, err := batch.Save(tx, file, original, "agreement-file", a.user, func(key uint) string {
			return fmt.Sprintf("agreement-files/%d/%d/%d.%s", a.agreement, doc.ID, key, ext)
		})
		if err != nil {
			return err
		}
		return tx.Create(&models.AgreementFileVersion{FileID: doc.ID, Number: doc.Version, StoredFileID: stored.ID, Comment: in.Comment, AuthorID: a.user}).Error
	})
	if err == nil {
		batch.Commit()
		response = doc
	}
	return response, err
}
