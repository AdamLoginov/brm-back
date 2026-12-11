package models

// План и версия принадлежат одному договору. Фактические записи хранятся отдельно.
type WorkPlan struct {
	AgreementID uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Version     uint      `json:"version"`
	Rows        []PlanRow `gorm:"serializer:json" json:"rows"`
}

type PlanRow struct {
	BoardOrder int    `json:"board_order,omitempty"`
	Milestone  bool   `json:"milestone,omitempty"`
	Status     string `json:"status,omitempty"`
	Priority   string `json:"priority,omitempty"`
	Color      string `json:"color,omitempty"`
	AssigneeID uint   `json:"assignee_id,omitempty"`

	ID       string   `json:"id"`
	Parent   string   `json:"parent"`
	Stage    bool     `json:"stage"`
	Name     string   `json:"name"`
	Start    string   `json:"start"`
	End      string   `json:"end"`
	Hours    float64  `json:"hours"`
	Assignee string   `json:"assignee"`
	After    []string `json:"after"`
}
