// --------- новый код chat: журнал действий пользователей
package models

import "time"

type ActivityLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UserID    uint      `gorm:"not null" json:"user_id"`
	UserLogin string    `gorm:"not null" json:"user_login"`
	Action    string    `gorm:"not null" json:"action"`
	Object    string    `gorm:"not null" json:"object"`
}

// --------- конец нового кода chat
