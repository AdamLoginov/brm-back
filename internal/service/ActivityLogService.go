// --------- новый код chat: журнал показывает только изменения видимых пользователю данных.
package service

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"project/internal/access" // новый код chat
	"project/internal/database"
	"project/internal/models"

	"gorm.io/gorm"
)

type ActivityEntry struct {
	ID         uint                   `json:"id"`
	CreatedAt  time.Time              `json:"created_at"`
	UserLogin  string                 `json:"user_login"`
	Action     string                 `json:"action"`
	Object     string                 `json:"object"`
	Preview    *models.ActivityChange `json:"preview"`
	HasDetails bool                   `json:"has_details"`
}

type activityPreview struct {
	first      *models.ActivityChange
	action     string
	sawRaw     bool
	hasDetails bool
	cursor     uint
}

func shortenActivityText(value string) string {
	if utf8.RuneCountInString(value) <= 90 {
		return value
	}
	return string([]rune(value)[:89]) + "…"
}

// Видимость кадровых данных одинакова в анонсе и подробностях журнала.
func employeeActivityChange(db *gorm.DB, row models.ActivityChange) (models.ActivityChange, bool) {
	change, ok := database.PublicActivityChange(row)
	rights, scoped := access.EmployeeRights(db.Statement.Context)
	if !ok || !scoped || !strings.HasPrefix(change.Object, "Карточка сотрудника") {
		return change, ok
	}
	if !rights.ViewEmployees {
		return models.ActivityChange{}, false
	}
	if !rights.ViewEmployeeSalary {
		visible := change.Fields[:0]
		for _, field := range change.Fields {
			if field.Label != "Ставка за смену, ₽" && field.Label != "Официальная зарплата в месяц" {
				visible = append(visible, field)
			}
		}
		change.Fields = visible
	}
	return change, len(change.Fields) > 0
}
func needsActivityDetails(change models.ActivityChange) bool {
	if len(change.Fields) > 1 || utf8.RuneCountInString(change.Object) > 90 {
		return true
	}
	for _, field := range change.Fields {
		for _, value := range []*string{field.Before, field.After} {
			if value != nil && (utf8.RuneCountInString(*value) > 90 || strings.Contains(*value, "\n")) {
				return true
			}
		}
	}
	return false
}

// Берём несколько строк по индексу каждого действия одновременно. Массовый импорт
// перестаёт участвовать в запросе, как только набрано достаточно для его анонса.
func activityPreviews(db *gorm.DB, logs []models.ActivityLog) (map[uint]*activityPreview, error) {
	states := make(map[uint]*activityPreview, len(logs))
	pending := make([]uint, 0, len(logs))
	for _, log := range logs {
		states[log.ID] = &activityPreview{action: log.Action}
		pending = append(pending, log.ID)
	}
	for batch := 8; len(pending) > 0; batch = min(batch*2, 128) {
		queries := make([]string, 0, len(pending))
		args := make([]any, 0, 3*len(pending))
		for _, id := range pending {
			queries = append(queries, "SELECT * FROM (SELECT id, activity_log_id, object, action, fields FROM activity_changes WHERE activity_log_id = ? AND id > ? ORDER BY id LIMIT ?)")
			args = append(args, id, states[id].cursor, batch)
		}
		var rows []models.ActivityChange
		if err := db.Raw(strings.Join(queries, " UNION ALL ")+" ORDER BY activity_log_id, id", args...).Scan(&rows).Error; err != nil {
			return nil, err
		}
		counts := make(map[uint]int, len(pending))
		for _, row := range rows {
			state := states[row.ActivityLogID]
			state.sawRaw, state.cursor = true, row.ID
			counts[row.ActivityLogID]++
			// Если удаление категории сначала очистило её у расхода, анонсируем само удаление.
			if state.hasDetails && state.first.Action == state.action {
				continue
			}
			visible, ok := employeeActivityChange(db, row)
			if !ok {
				continue
			}
			if state.first != nil {
				state.hasDetails = true
				if visible.Action == state.action && state.first.Action != state.action {
					state.first = &visible
				}
				continue
			}
			state.first = &visible
			state.hasDetails = needsActivityDetails(visible)
		}
		next := pending[:0]
		for _, id := range pending {
			if !states[id].hasDetails && counts[id] == batch {
				next = append(next, id)
			}
		}
		pending = next
	}
	return states, nil
}

// новый код chat: точный итог считается после исключения скрытых изменений.
func ReadActivityEntries(db *gorm.DB, before uint, limit, offset int, countAll bool) ([]ActivityEntry, bool, int, error) {
	items := make([]ActivityEntry, 0, limit)
	total := 0
	pageSize := max(24, limit+1)
	for {
		var logs []models.ActivityLog
		q := db.Session(&gorm.Session{}).Order("id DESC").Limit(pageSize)
		if before != 0 {
			q = q.Where("id < ?", before)
		}
		if err := q.Find(&logs).Error; err != nil {
			return nil, false, 0, err
		}
		states, err := activityPreviews(db.Session(&gorm.Session{NewDB: true}), logs)
		if err != nil {
			return nil, false, 0, err
		}
		for _, log := range logs {
			if !access.CanReadJournal(db, log.AccessScope) {
				continue
			} // новый код chat
			state := states[log.ID]
			heading := database.PublicActivityHeading(log.Object)
			switch heading {
			case "Удаление уведомления", "Отметка о прочтении уведомления", "Отметка о прочтении всех уведомлений":
				// Содержимое личных уведомлений остаётся закрытым.
				state.sawRaw = false
			case "Копия документа Word", "Настройки шаблона Word", "Платёжный календарь", "Перечень работ", "Группа работ в книге", "Права пользователя", "Ставка за смену в табеле":
				if state.first != nil && heading != state.first.Object {
					state.first.Object = heading + " · " + state.first.Object
				}
			}
			if state.first != nil {
				heading = state.first.Object
			} else if state.sawRaw || heading == "" {
				continue
			}
			total++
			if total <= offset {
				continue
			}
			if len(items) == limit {
				if countAll {
					continue
				}
				return items, true, total, nil
			}
			if state.first != nil && state.hasDetails {
				heading = shortenActivityText(heading)
				state.first.Object = heading
				if len(state.first.Fields) > 0 {
					state.first.Fields = state.first.Fields[:1]
					field := &state.first.Fields[0]
					for _, value := range []*string{field.Before, field.After} {
						if value != nil {
							*value = shortenActivityText(*value)
						}
					}
				}
			}
			login := log.UserLogin
			if login == "Пользователь № "+strconv.FormatUint(uint64(log.UserID), 10) {
				login = "Пользователь"
			}
			items = append(items, ActivityEntry{ID: log.ID, CreatedAt: log.CreatedAt, UserLogin: login,
				Action: log.Action, Object: heading, Preview: state.first, HasDetails: state.hasDetails})
		}
		if len(logs) < pageSize {
			return items, total-offset > limit, total, nil
		}
		before = logs[len(logs)-1].ID
	}
}

func ReadActivityChanges(db *gorm.DB, eventID, after uint, limit int) ([]models.ActivityChange, bool, error) {
	// новый код chat: прямой запрос подробностей подчиняется тем же правам.
	if _, restricted := access.From(db.Statement.Context); restricted {
		var event models.ActivityLog
		if err := db.Session(&gorm.Session{NewDB: true}).First(&event, eventID).Error; err != nil {
			return nil, false, err
		}
		if !access.CanReadJournal(db, event.AccessScope) {
			return []models.ActivityChange{}, false, nil
		}
	}
	items := make([]models.ActivityChange, 0, limit)
	batch := max(64, limit+1)
	for {
		var rows []models.ActivityChange
		err := db.Where("activity_log_id = ? AND id > ?", eventID, after).Order("id").Limit(batch).Find(&rows).Error
		if err != nil {
			return nil, false, err
		}
		for _, row := range rows {
			visible, ok := employeeActivityChange(db, row)
			if !ok {
				continue
			}
			if len(items) == limit {
				return items, true, nil
			}
			items = append(items, visible)
		}
		if len(rows) < batch {
			return items, false, nil
		}
		after = rows[len(rows)-1].ID
	}
}

// --------- конец нового кода chat
