package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"project/internal/database"
	"project/internal/models"
)

func validatePlan(rows []models.PlanRow) error {
	byID := map[string]models.PlanRow{}
	for _, r := range rows {
		if r.ID == "" || byID[r.ID].ID != "" || strings.TrimSpace(r.Name) == "" || r.Hours < 0 {
			return errors.New("Проверьте название, часы и идентификатор строки")
		}
		for _, v := range []string{r.Start, r.End} {
			if v != "" {
				if _, err := time.Parse(time.DateOnly, v); err != nil {
					return errors.New("Некорректная дата")
				}
			}
		}
		if r.Start != "" && r.End != "" && r.Start > r.End {
			return errors.New("Окончание раньше начала")
		}
		if r.Milestone && (r.Stage || r.Start != r.End) {
			return errors.New("Вехе нужна одна дата")
		}
		byID[r.ID] = r
	}
	state := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		if state[id] == 1 {
			return errors.New("Циклическая связь между работами")
		}
		if state[id] == 2 {
			return nil
		}
		state[id] = 1
		r := byID[id]
		if r.Parent != "" && !byID[r.Parent].Stage {
			return errors.New("Некорректный этап")
		}
		for _, pred := range r.After {
			if r.Stage || byID[pred].ID == "" || byID[pred].Stage {
				return errors.New("Выберите работу-предшественника")
			}
			if err := visit(pred); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	// Проверяем дерево отдельно от графа зависимостей.
	checked := map[string]bool{}
	for id := range byID {
		path := map[string]bool{}
		for cur := id; cur != "" && !checked[cur]; cur = byID[cur].Parent {
			if path[cur] {
				return errors.New("Нельзя поместить этап внутрь своего потомка")
			}
			path[cur] = true
		}
		for cur := range path {
			checked[cur] = true
		}
	}
	for id := range byID {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func WorkPlanHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil || id == 0 {
		http.Error(w, "Некорректный договор", 400)
		return
	}
	db := database.ForRequest(r)
	plan := models.WorkPlan{AgreementID: uint(id), Rows: []models.PlanRow{}}
	if r.Method == http.MethodGet {
		err = db.First(&plan, "agreement_id=?", id).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			http.Error(w, "Ошибка загрузки плана", 500)
			return
		}
		workJSON(w, plan)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if !workDecode(w, r, &plan) {
		return
	}
	if err = validatePlan(plan.Rows); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	version := plan.Version
	plan.Version++
	var result *gorm.DB
	if version == 0 {
		result = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&plan)
	} else {
		result = db.Model(&plan).Where("agreement_id=? AND version=?", id, version).Select("Rows", "Version").Updates(&plan)
	}
	if result.Error != nil {
		http.Error(w, "Ошибка сохранения плана", 500)
		return
	}
	if result.RowsAffected == 0 {
		http.Error(w, "План изменён другим пользователем. Откройте актуальную версию.", 409)
		return
	}
	workJSON(w, map[string]uint{"version": plan.Version})
}
