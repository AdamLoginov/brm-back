// --------- новый код chat: журнал действий пользователей
package models

import "time"

type ActivityLog struct {
	AccessScope string    `json:"-"` // новый код chat: договоры и разделы исходной операции.
	ID          uint      `gorm:"primaryKey" json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	UserID      uint      `gorm:"not null" json:"user_id"`
	UserLogin   string    `gorm:"not null" json:"user_login"`
	Action      string    `gorm:"not null" json:"action"`
	Object      string    `gorm:"not null" json:"object"`
}

// новый код chat: изменения одной строки, зафиксированные вместе с операцией в журнале
type ActivityChange struct {
	ID            uint                  `gorm:"primaryKey;index:activity_change_page,priority:2" json:"id"`
	ActivityLogID uint                  `gorm:"not null;index:activity_change_page,priority:1" json:"-"`
	Object        string                `gorm:"not null" json:"object"`
	Action        string                `gorm:"not null" json:"action"`
	Fields        []ActivityFieldChange `gorm:"serializer:json;type:text;not null" json:"fields"`
}

type ActivityFieldChange struct {
	Label  string  `json:"label"`
	Before *string `json:"before"`
	After  *string `json:"after"`
	Hidden bool    `json:"hidden,omitempty"`
}

// --------- конец нового кода chat
