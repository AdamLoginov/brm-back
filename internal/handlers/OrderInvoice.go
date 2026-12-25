package handlers

import (
	"fmt"
	"net/http"
	"project/internal/database"
	"project/internal/middleware"
	"project/internal/models"
	"project/internal/service"
	"strconv"
)

func UploadOrderInvoice(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.Error(w, "Некорректный номер заказа", 400)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, service.MaxStoredFileSize+(1<<20))
	if err = r.ParseMultipartForm(2 << 20); err != nil {
		http.Error(w, "Не удалось прочитать файл. Максимальный размер — 64 МБ.", 400)
		return
	}
	defer r.MultipartForm.RemoveAll()
	if len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["file"]) != 1 {
		http.Error(w, "Выберите один файл счёта", 400)
		return
	}
	header := r.MultipartForm.File["file"][0]
	if header.Size == 0 || header.Size > service.MaxStoredFileSize {
		http.Error(w, "Нужен непустой файл до 64 МБ", 400)
		return
	}
	file, err := header.Open()
	if err != nil {
		http.Error(w, "Не удалось открыть файл", 400)
		return
	}
	defer file.Close()
	service.FileStorageMutex.Lock()
	defer service.FileStorageMutex.Unlock()
	batch := &service.FileStorageBatch{}
	defer batch.Close()
	tx := database.ForRequest(r).Begin()
	defer tx.Rollback()
	var order models.Order
	if tx.First(&order, id).Error != nil {
		http.Error(w, "Заказ не найден", 404)
		return
	}
	name := service.SafeOriginalName(header.Filename)
	stored, err := batch.Save(tx, file, name, "order_invoice", middleware.CurrentUserID(r), func(fid uint) string {
		return fmt.Sprintf("orders/%d/invoices/%d_%s", order.ID, fid, name)
	})
	if err != nil {
		http.Error(w, "Не удалось загрузить файл счёта", 500)
		return
	}
	attachment := models.Attachment{StoredFileID: &stored.ID, FileName: name, FileSize: stored.Size, MimeType: stored.MIMEType}
	old := order.AttachmentID
	if tx.Omit("EmailID").Create(&attachment).Error != nil || tx.Model(&order).Updates(map[string]any{"attachment_id": attachment.ID, "status": false}).Error != nil {
		http.Error(w, "Не удалось прикрепить счёт", 500)
		return
	}
	// Почтовые вложения и файлы, используемые другими заказами, остаются доступными.
	if old != 0 {
		owned := tx.Model(&models.StoredFile{}).Select("id").Where("kind = ? AND storage_key LIKE ?", "order_invoice", fmt.Sprintf("orders/%d/invoices/%%", order.ID))
		if tx.Where("id = ? AND email_id IS NULL AND stored_file_id IN (?) AND NOT EXISTS (SELECT 1 FROM orders WHERE attachment_id = ?)", old, owned, old).Delete(&models.Attachment{}).Error != nil {
			http.Error(w, "Не удалось заменить счёт", 500)
			return
		}
	}
	if tx.Commit().Error != nil {
		http.Error(w, "Не удалось сохранить счёт", 500)
		return
	}
	batch.Commit()
	w.WriteHeader(http.StatusNoContent)
}
