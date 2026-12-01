// --------- новый код chat: соединение операции для записи точных изменений журнала
package database

import (
	"context"
	"net/http"

	"gorm.io/gorm"
)

type requestDBKey struct{}

func WithRequestDB(r *http.Request, db *gorm.DB) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), requestDBKey{}, db))
}

func ForRequest(r *http.Request) *gorm.DB {
	if db, ok := r.Context().Value(requestDBKey{}).(*gorm.DB); ok {
		return db
	}
	return DB
}

// --------- конец нового кода chat
