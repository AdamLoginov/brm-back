package handlers

import (
	"net/http"
	"project/internal/access"
	"project/internal/models"
	"strings"
	"unicode/utf8"
)

func (a archiveSession) folder(r *http.Request, in archiveRequest) error {
	var c models.AgreementFileCategory
	db := a.db
	if rights, ok := access.From(r.Context()); ok {
		var inaccessible int64
		if err := db.Model(&models.AgreementFile{}).Where("agreement_id NOT IN ?", rights.IDs("files")).Count(&inaccessible).Error; err != nil {
			return err
		}
		if inaccessible != 0 {
			return archiveError("Недостаточно прав на договоры")
		}
	}
	if raw := r.PathValue("folderId"); raw != "" {
		id, err := consumableID(raw)
		if err != nil {
			return invalidArchive
		}
		if err = db.First(&c, id).Error; err != nil {
			return err
		}
		var children int64
		if err = db.Model(&models.AgreementFileCategory{}).Where("parent_id=?", id).Count(&children).Error; err != nil {
			return err
		}
		if children > 0 && (r.Method == "DELETE" || in.ParentID != 0) {
			return archiveError("Сначала переместите подкатегории")
		}
	}
	previous := c.ParentID
	if r.Method == "DELETE" {
		if in.CategoryID == c.ID {
			return invalidArchive
		}
		if err := a.category(in.CategoryID); err != nil {
			return err
		}
		var docs []models.AgreementFile
		if err := db.Where("category_id=?", c.ID).Find(&docs).Error; err != nil {
			return err
		}
		agreements := map[uint]bool{}
		for _, d := range docs {
			agreements[d.AgreementID] = true
		}
		if len(docs) != in.Count || len(agreements) != in.Contracts {
			return archiveError("Количество документов изменилось. Обновите список")
		}
		for _, d := range docs {
			if err := db.Model(&d).Update("category_id", in.CategoryID).Error; err != nil {
				return err
			}
		}
		if err := db.Delete(&c).Error; err != nil {
			return err
		}
		return a.reorder(previous, 0, 0)
	}
	if in.ParentID != 0 {
		if in.ParentID == c.ID {
			return invalidArchive
		}
		var parent models.AgreementFileCategory
		if err := db.First(&parent, in.ParentID).Error; err != nil {
			return err
		}
		if parent.ParentID != 0 {
			return archiveError("Разрешены только два уровня категорий")
		}
	}
	c.Name = strings.Join(strings.Fields(in.Name), " ")
	if c.Name == "" || utf8.RuneCountInString(c.Name) > 120 {
		return invalidArchive
	}
	c.ParentID = in.ParentID
	var siblings []models.AgreementFileCategory
	if err := db.Where("parent_id=? AND id<>?", in.ParentID, c.ID).Find(&siblings).Error; err != nil {
		return err
	}
	for _, other := range siblings {
		if strings.EqualFold(c.Name, other.Name) {
			return archiveError("В этой группе уже есть такая категория")
		}
	}
	if err := db.Save(&c).Error; err != nil {
		return err
	}
	if previous != c.ParentID {
		if err := a.reorder(previous, 0, 0); err != nil {
			return err
		}
	}
	return a.reorder(c.ParentID, c.ID, in.Priority)
}
func (a archiveSession) reorder(parent, id uint, priority int) error {
	var items []models.AgreementFileCategory
	if err := a.db.Where("parent_id=?", parent).Order("priority,id").Find(&items).Error; err != nil {
		return err
	}
	if priority < 1 || priority > len(items) {
		priority = len(items)
	}
	n := 1
	for _, item := range items {
		pos := priority
		if item.ID != id {
			if id != 0 && n == priority {
				n++
			}
			pos = n
			n++
		}
		if item.Priority != pos {
			if err := a.db.Model(&item).Update("priority", pos).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
