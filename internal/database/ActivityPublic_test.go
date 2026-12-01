// --------- новый код chat: прежние записи также проходят проверку видимости
package database

import (
	"strings"
	"testing"

	"project/internal/models"
)

func TestPublicActivityChange(t *testing.T) {
	value := func(s string) *string { return &s }
	test := models.ActivityChange{Object: "Карточка сотрудника № 17 · Иванов Иван", Action: "update", Fields: []models.ActivityFieldChange{
		{Label: "Договор №", Before: value("44"), After: value("50")},
		{Label: "Неизвестное поле", After: value("внутреннее значение")},
		{Label: "Пароль", Hidden: true, After: value("секрет")},
		{Label: "Ставка за смену, ₽", Before: value("3000"), After: value("3500")},
	}}
	got, ok := PublicActivityChange(test)
	if !ok || got.Object != "Сотрудник Иванов Иван" || len(got.Fields) != 1 || *got.Fields[0].After != "3500" {
		t.Fatalf("public change: %+v", got)
	}
	for _, row := range []models.ActivityChange{
		{Object: "Пользователь № 3 · Автор", Action: "update", Fields: []models.ActivityFieldChange{{Label: "Пароль", Hidden: true}}},
		{Object: "Загруженный файл № 2 · файл.pdf", Action: "create", Fields: []models.ActivityFieldChange{{Label: "Имя файла", After: value("файл.pdf")}}},
		{Object: "Неизвестная таблица № 2", Action: "create", Fields: []models.ActivityFieldChange{{Label: "Наименование", After: value("служебное")}}},
		{Object: "Расход № 1", Action: "update", Fields: []models.ActivityFieldChange{{Label: "Категория №", Before: value("4")}}},
	} {
		if row, ok := PublicActivityChange(row); ok {
			t.Errorf("published internal change: %+v", row)
		}
	}
	row, ok := PublicActivityChange(models.ActivityChange{
		Object: "Отметка табеля № 55 · Карточка сотрудника № 23 · 01.11.2026", Action: "update",
		Fields: []models.ActivityFieldChange{{Label: "Часы или отметка", Before: value("8"), After: value("11")}},
	})
	if !ok || row.Object != "Отметка табеля 01.11.2026" {
		t.Fatalf("legacy caption: %q", row.Object)
	}
	work := models.ActivityChange{Object: "Материал склада № 65 · Сталь № 65", Action: "create",
		Fields: []models.ActivityFieldChange{{Label: "Наименование", After: value("Сталь № 65")}, {Label: "Номенклатурный номер", After: value("")}}}
	row, ok = PublicActivityChange(work)
	if !ok || !strings.HasSuffix(row.Object, "Сталь № 65") || len(row.Fields) != 1 {
		t.Fatalf("visible business number: %+v", row)
	}
}

func TestPublicActivityVisibilityByStatus(t *testing.T) {
	yes, no, salary := "Да", "Нет", "35000,00 ₽"
	row, ok := PublicActivityChange(models.ActivityChange{Object: "Карточка сотрудника № 7", Action: "update",
		Fields: []models.ActivityFieldChange{
			{Label: "Официальная зарплата в месяц", Before: &salary, After: &salary},
			{Label: "Устроен официально", Before: &yes, After: &no},
		}})
	if !ok || len(row.Fields) != 2 || row.Fields[0].Before == nil || row.Fields[0].After != nil {
		t.Fatalf("employment condition: %+v", row)
	}
	conditional := models.ActivityChange{Object: "Карточка сотрудника № 7", Action: "update",
		Fields: []models.ActivityFieldChange{{Label: "Официальная зарплата в месяц", After: &salary}}}
	if _, ok := PublicActivityChange(conditional); ok {
		t.Fatal("published legacy salary without its employment status")
	}
	conditional.Fields = append(conditional.Fields, models.ActivityFieldChange{Label: "Устроен официально", Before: &yes, After: &yes})
	if visible, ok := PublicActivityChange(conditional); !ok || len(visible.Fields) != 1 || visible.Fields[0].After == nil {
		t.Fatal("lost visible change of official salary")
	}
	if PublicActivityHeading("Расход № 33 · договор № 45") != "Расход" ||
		PublicActivityHeading("Нераспознанный раздел № 3") != "" {
		t.Fatal("unexpected legacy heading")
	}
}

func TestPublicActivityReferenceNames(t *testing.T) {
	list, rawIDs, number := "Иванов Иван, Петров Пётр", "[33,44]", "1013"
	row, ok := PublicActivityChange(models.ActivityChange{
		Object: "Месячный табель № 20", Action: "update",
		Fields: []models.ActivityFieldChange{
			{Label: "Скрыты сотрудники №", After: &rawIDs},
			{Label: "Скрытые сотрудники", After: &list},
		},
	})
	if !ok || len(row.Fields) != 1 || *row.Fields[0].After != list {
		t.Fatalf("employee selection: %+v", row)
	}
	row, ok = PublicActivityChange(models.ActivityChange{Object: "Работа в смене № 1", Action: "update",
		Fields: []models.ActivityFieldChange{{Label: "Позиция", After: &number}, {Label: "Позиция №", After: &number}}})
	if !ok || len(row.Fields) != 1 || row.Fields[0].Label != "Позиция" || *row.Fields[0].After != number {
		t.Fatalf("public position number: %+v", row)
	}
}

// --------- конец нового кода chat
