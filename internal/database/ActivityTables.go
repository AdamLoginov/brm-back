package database

// --------- новый код chat: предметные поля для журнала действий
// В журнал попадают только явно перечисленные поля. Для пароля сохраняется
// факт изменения без значений, для файлов — имя и метаданные.
var activityTables = buildActivityTables()

func ActivityTables() []ActivityTable {
	return activityTables
}

func buildActivityTables() []ActivityTable {
	table := func(name, label string, fields ...ActivityField) ActivityTable {
		return ActivityTable{Name: name, Label: label, Fields: fields}
	}
	field := func(name, label string) ActivityField {
		return ActivityField{Name: name, Label: label}
	}
	formatted := func(name, label, format string) ActivityField {
		return ActivityField{Name: name, Label: label, Format: format}
	}
	flag := func(name, label string) ActivityField { return formatted(name, label, "bool") }
	money := func(name, label string) ActivityField { return formatted(name, label, "kopecks") }

	name := field("name", "Наименование")
	agreement := field("agreement_id", "Договор №")
	employee := field("employee_card_id", "Карточка сотрудника №")
	employeeName := field("employee_name", "ФИО сотрудника")
	category := field("category_id", "Категория №")
	date := field("date", "Дата")
	month := field("month", "Месяц")
	year := field("year", "Год")
	comment := field("comment", "Комментарий")
	status := field("status", "Статус")
	amount := money("amount_kopecks", "Сумма")
	timesheet := field("time_sheet_month_id", "Табель №")
	workshop := field("workshop_id", "Цех №")
	block := field("block_id", "Блок №")
	shift := field("shift_id", "Запись смены №")
	unit := field("unit_id", "Единица измерения №")
	hours := formatted("hours_hundredths", "Часы", "hundredths")
	quantity := formatted("quantity_thousandths", "Количество", "thousandths")
	material := field("material_id", "Материал №")
	storedFile := field("stored_file_id", "Файл №")
	fileName := field("file_name", "Имя файла")
	fileSize := field("file_size", "Размер файла, байт")
	mime := field("mime_type", "Тип файла")
	manager := field("manager_card_id", "Контакт поставщика №")
	order := field("order_id", "Заказ №")
	task := field("task_id", "Задача №")
	author := field("author_user_id", "Пользователь №")
	closedAt := field("closed_at", "Дата закрытия")
	settled := flag("is_settled", "Закрыто")

	return []ActivityTable{
		table("agreements", "Договор",
			name, field("short_name", "Краткое наименование"), field("number", "Номер договора"),
			field("customer", "Заказчик"), field("address", "Адрес"), field("price", "Стоимость, ₽"),
			field("date_end", "Дата окончания"), status),
		table("agreement_contacts", "Контакт договора",
			agreement, field("full_name", "ФИО"), field("position", "Должность"),
			field("phones", "Телефоны"), field("emails", "Электронная почта"), comment),
		table("estimates", "Смета", name, agreement),
		table("materials", "Материал сметы",
			field("estimate_id", "Смета №"), field("id_smeta", "Номер в смете"), name,
			field("type_unit", "Единица измерения"), field("quantity", "Количество"), field("price_smeta", "Сметная цена, ₽")),
		table("suplers", "Поставщик", name, field("link", "Ссылка")),
		table("category_suppliers", "Категория поставщиков", name),
		table("supplier_categories", "Категория поставщика",
			field("suplers_id", "Поставщик №"), field("category_suppliers_id", "Категория №")),
		table("manager_cards", "Контакт поставщика",
			field("supplier_id", "Поставщик №"), field("full_name", "ФИО"),
			field("email", "Электронная почта"), field("phone_number", "Телефон")),
		table("orders", "Заказ",
			agreement, manager, field("message", "Текст заказа"), flag("status", "Статус заказа"),
			flag("is_paid", "Оплачен"), field("attachment_id", "Вложение №"), comment),
		table("order_materials", "Материал заказа", order, material,
			field("quanity", "Количество"), field("price_order", "Цена заказа, ₽"), comment),
		table("dialogs", "Переписка по заказу", order, manager, field("email_to", "Адрес получателя")),
		table("emails", "Письмо",
			field("dialog_id", "Переписка №"), field("email_to", "Кому"), field("email_from", "От кого"),
			field("title", "Тема"), field("message", "Текст письма"), field("in_reply_to", "Ответ на письмо"),
			flag("is_read", "Прочитано")),
		table("attachments", "Вложение письма", field("email_id", "Письмо №"), fileName, fileSize, mime, storedFile),

		table("employee_cards", "Карточка сотрудника",
			field("surname", "Фамилия"), field("name", "Имя"), field("middle_name", "Отчество"),
			field("date_of_birht", "Дата рождения"), field("place_of_residence", "Место жительства"),
			field("marital_status", "Семейное положение"), field("education", "Образование"), field("expenses", "Опыт работы"),
			field("pasport_serial", "Серия паспорта"), field("pasport_number", "Номер паспорта"), field("snils", "СНИЛС"),
			field("phone", "Основной телефон"), field("phones", "Телефоны"), field("email", "Электронная почта"),
			field("profession", "Должность"), agreement, field("start_date", "Дата начала работы"),
			flag("status", "Сотрудник уволен"), field("dismissal_date", "Дата увольнения"),
			field("salary_rate", "Ставка за смену, ₽"), flag("officially_employed", "Устроен официально"),
			field("employment_order_number", "Номер приказа"), field("employment_order_date", "Дата приказа"),
			money("monthly_salary_kopecks", "Официальная зарплата в месяц"), flag("has_alimony", "Платит алименты"),
			flag("is_itr", "Сотрудник ИТР"), field("clothing_size", "Размер одежды"),
			field("shoe_size", "Размер обуви"), field("height_cm", "Рост, см")),
		table("employee_specializations", "Специализация", name),
		table("employee_card_specializations", "Специализация сотрудника",
			employee, field("employee_specialization_id", "Специализация №")),
		table("employee_document_groups", "Надкатегория документов", name, field("priority", "Приоритет")),
		table("category_employee_documents", "Категория документов",
			field("category_name", "Наименование"), field("group_id", "Надкатегория №")),
		table("employee_documents", "Документ сотрудника",
			employee, field("document_name", "Название документа"), flag("document_real", "Оригинал документа"),
			field("category_employee_document_id", "Категория №"), fileName, fileSize, mime, storedFile),
		table("stored_files", "Загруженный файл",
			field("original_name", "Имя файла"), field("size", "Размер файла, байт"), mime,
			field("uploaded_by", "Загрузил пользователь №"), field("kind", "Назначение файла")),
		table("users", "Пользователь", field("login", "Логин"), employee,
			ActivityField{Name: "password", Label: "Пароль", Hidden: true}),
		table("tasks", "Задача",
			field("message", "Текст задачи"), field("priority", "Приоритет"), flag("status", "Выполнена"),
			field("from_user_id", "Автор №"), field("to_user_id", "Исполнитель №"), field("due_date", "Срок выполнения"),
			field("completed_at", "Дата выполнения"), field("completed_by_id", "Выполнил пользователь №")),
		table("task_assignees", "Исполнитель задачи", task, field("user_id", "Пользователь №")),
		table("task_attachments", "Вложение задачи", task, field("name", "Имя файла"), field("mime", "Тип файла"), storedFile),
		table("notifications", "Уведомление",
			field("recipient_id", "Получатель №"), task, field("actor_id", "Автор действия №"),
			field("actor_name", "Имя автора действия"), field("kind", "Вид уведомления"),
			field("task_message", "Текст задачи"), field("read_at", "Дата прочтения")),

		table("time_sheet_months", "Месячный табель",
			agreement, month, year, field("shift_hours", "Часы в смене"), money("absence_penalty_kopecks", "Штраф за прогул"),
			money("daily_allowance_kopecks", "Суточные за день"), field("daily_allowance_disabled_ids", "Отключены суточные у сотрудников №"),
			field("hidden_employee_ids", "Скрыты сотрудники №")),
		table("timesheet_month_employees", "Сотрудник в табеле", timesheet, employee),
		table("time_sheets", "Отметка табеля", timesheet, agreement, employee, date, field("status", "Часы или отметка")),
		table("daily_allowance_accruals", "Начисление суточных", agreement, timesheet, employee, employeeName, date, amount),
		table("daily_allowance_payments", "Выдача суточных", agreement, timesheet, employee, employeeName, date, amount),
		table("employee_balances", "Баланс сотрудника", employee, field("balance_salary", "Баланс, ₽")),
		table("payments", "Выплата", agreement, employee, date, field("summ", "Сумма, ₽"),
			field("message", "Описание"), status, field("flag", "Отметка")),
		table("salary_accruals", "Начисление зарплаты",
			agreement, timesheet, employee, employeeName, field("total_hours", "Отработано часов"),
			field("shift_hours", "Часы в смене"), money("salary_rate_kopecks", "Ставка за смену"), amount),
		table("salary_advances", "Аванс", agreement, employee, employeeName, date, amount, comment, settled),
		table("salary_penalties", "Штраф", agreement, employee, employeeName, date, amount, comment, status, closedAt,
			field("source_time_sheet_month_id", "Табель назначения №"), field("source_time_sheet_id", "Отметка табеля №")),
		table("salary_bonus", "Премия", agreement, employee, employeeName, month, year, amount, comment, flag("is_paid", "Выплачена")),
		table("salary_debts", "Долг", agreement, employee, employeeName, date, amount, field("side", "Кто должен"), comment,
			flag("is_closed", "Закрыт"), field("source_approval_id", "Согласование №")),
		table("salary_alimonies", "Алименты", employee, employeeName, date, amount, comment, settled, closedAt,
			field("settlement_approval_id", "Согласование №")),
		table("salary_alimony_employee_histories", "Сотрудник в списке алиментов договора", agreement, employee),
		table("salary_payment_drafts", "Сохранённая выплата", agreement, timesheet, employee, amount),
		table("salary_approvals", "Согласование начисления", agreement, timesheet, employee, date, author,
			field("author_name", "Согласовал"), formatted("snapshot", "Согласованная выплата", approvalPaymentFormat)),
		table("salary_approval_batches", "Групповое согласование", author),
		table("expense_categories", "Категория расходов", name),
		table("expenses", "Расход", agreement, employee, field("name", "Назначение"), category, field("account", "Счёт"),
			field("expense_date", "Дата расхода"), field("price", "Сумма, ₽"), flag("is_reimbursed", "Возмещён")),

		table("tools", "Инструмент", name, agreement, employee, field("inv_number", "Инвентарный номер"),
			field("serial_number", "Серийный номер"), field("status", "Состояние"),
			field("inspection_date", "Дата проверки"), field("next_inspection_date", "Следующая проверка")),
		table("ppes", "СИЗ", name, agreement, employee, field("size", "Размер"), field("category", "Категория"), money("price_kopecks", "Цена")),
		table("consumable_categories", "Категория расходников", name),
		table("consumables", "Расходник", name, agreement, category, field("added_date", "Дата добавления"), field("quantity", "Количество, шт.")),

		table("measurement_units", "Единица измерения", name),
		table("agreement_workshops", "Цех", agreement, name, field("statement_signers", "Подписанты ведомости")),
		table("agreement_work_blocks", "Блок", agreement, workshop, name),
		table("agreement_work_positions", "Позиция", agreement, block, field("number", "Номер позиции"), name),
		table("work_order_books", "Книга наряд-заданий", agreement, month, year),
		table("work_order_days", "День книги наряд-заданий", field("book_id", "Книга №"), date),
		table("work_order_shifts", "Смена", agreement, field("day_id", "День книги №"), workshop, field("number", "Номер смены")),
		table("work_order_employees", "Сотрудник смены", shift, employee, employeeName, hours),
		table("work_order_tasks", "Работа в смене",
			shift, name, block, field("position_id", "Позиция №"), unit, formatted("quantity_thousandths", "Объём", "thousandths"),
			formatted("quantity_hundredths", "Объём в прежнем формате", "hundredths"), hours,
			flag("hours_not_specified", "Часы не указаны"), flag("accounted", "Не учтена")),
		table("warehouse_materials", "Материал склада", agreement, workshop, name, unit,
			field("nomenclature_number", "Номенклатурный номер"), money("unit_price_kopecks", "Цена за единицу")),
		table("warehouse_receipts", "Приход материала", material, date, quantity),
		table("work_order_materials", "Материал работы", field("task_id", "Работа №"), material, quantity),
	}
}

// --------- конец нового кода chat
