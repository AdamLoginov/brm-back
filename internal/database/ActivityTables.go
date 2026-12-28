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
	// новый код chat: названия выбранных в интерфейсе записей сохраняются в момент изменения.
	ref := func(name, label, table string) ActivityField {
		return ActivityField{Name: name, Label: label, Reference: table}
	}
	formatted := func(name, label, format string) ActivityField {
		return ActivityField{Name: name, Label: label, Format: format}
	}
	flag := func(name, label string) ActivityField { return formatted(name, label, "bool") }
	money := func(name, label string) ActivityField { return formatted(name, label, "kopecks") }

	name := field("name", "Наименование")
	agreement := ref("agreement_id", "Договор", "agreements")
	employee := ref("employee_card_id", "Сотрудник", "employee_cards")
	employeeName := field("employee_name", "ФИО сотрудника")
	date := field("date", "Дата")
	month := field("month", "Месяц")
	year := field("year", "Год")
	comment := field("comment", "Комментарий")
	status := field("status", "Статус")
	amount := money("amount_kopecks", "Сумма")
	timesheet := field("time_sheet_month_id", "Табель №")
	workshop := ref("workshop_id", "Цех", "agreement_workshops")
	block := ref("block_id", "Блок", "agreement_work_blocks")
	shift := field("shift_id", "Запись смены №")
	unit := ref("unit_id", "Единица измерения", "measurement_units")
	hours := formatted("hours_hundredths", "Часы", "hundredths")
	quantity := formatted("quantity_thousandths", "Количество", "thousandths")
	warehouseMaterial := ref("material_id", "Материал", "warehouse_materials")
	storedFile := field("stored_file_id", "Файл №")
	fileName := field("file_name", "Имя файла")
	fileSize := field("file_size", "Размер файла, байт")
	mime := field("mime_type", "Тип файла")
	manager := ref("manager_card_id", "Контакт поставщика", "manager_cards")
	order := field("order_id", "Заказ №")
	task := ref("task_id", "Задача", "tasks")
	author := field("author_user_id", "Пользователь №")
	closedAt := field("closed_at", "Дата закрытия")
	settled := flag("is_settled", "Закрыто")

	return []ActivityTable{
		table("word_templates", "Шаблон Word", name, field("original", "Имя файла"),
			formatted("word_id", "Файл шаблона", "change_only"),
			formatted("actions", "Назначение полей", "change_only"),
			formatted("field_names", "Названия полей", "change_only"),
			formatted("marks", "Печати и подписи", "change_only")),
		table("word_documents", "Документ Word", name, field("template", "Шаблон"),
			formatted("word_id", "Файл документа", "change_only"),
			formatted("form_state", "Заполнение документа", "change_only")),
		table("work_plans", "План работ", agreement, field("version", "Версия"),
			formatted("rows", "Содержание плана", "change_only")),
		table("work_labels", "Наименование работы", agreement, name, unit),
		table("system_notification_rules", "Настройки уведомлений", flag("all_users", "Все пользователи"),
			formatted("user_ids", "Список получателей", "change_only")),
		table("access_grants", "Доступ к договору", agreement, field("section", "Раздел")),
		table("access_policies", "Права пользователя",
			flag("deny_new", "Закрывать доступ к новым договорам"),
			flag("manage_users", "Управление пользователями"), flag("manage_access", "Управление доступом"),
			flag("view_employees", "Просмотр сотрудников"), flag("edit_employees", "Изменение сотрудников"),
			flag("view_employee_salary", "Просмотр зарплат"), flag("edit_shift_rates", "Изменение ставок"),
			flag("approve_payments", "Согласование выплат"), flag("calendar_view", "Просмотр календаря"),
			flag("calendar_create", "Создание платежей"), flag("calendar_edit", "Изменение платежей"),
			flag("calendar_delete", "Удаление платежей"), flag("calendar_pay", "Исполнение платежей"),
			flag("calendar_repeat", "Повторение платежей"), flag("calendar_manage", "Управление календарём"),
			flag("calendar_balance", "Просмотр остатков")),
		table("companies", "Компания",
			field("name", "Краткое наименование"),
			field("full_name", "Полное наименование"),
			field("director_id", "Код сотрудника"),
			field("director", "Руководитель"),
			field("position", "Должность"),
			field("inn", "ИНН"),
			field("kpp", "КПП"),
			field("ogrn", "ОГРН"),
			field("okpo", "ОКПО"),
			field("legal_address", "Юридический адрес"),
			field("postal_address", "Почтовый адрес"),
			field("phone", "Телефон"),
			field("email", "Электронная почта"),
			field("accounts", "Банковские счета"),
			field("bank", "Банк"),
			field("bik", "БИК"),
			field("account", "Расчётный счёт"),
			field("correspondent", "Корреспондентский счёт"),
		),
		table("fin_accounts", "Счёт", name, date, money("opening", "Начало"), field("archived", "Архив"), field("bank", "Банк"), field("number", "Номер"), field("cash", "Наличные")),
		table("fin_categories", "Статья", name, field("parent", "Группа"), field("income", "Доход"), field("archived", "Архив")),
		table("fin_plans", "Плановый платёж", name, date, money("amount", "Сумма"), field("account", "Счёт"), field("agreement", "Договор"), field("closed", "Закрыт"), field("income", "Доход"), field("category", "Статья"), field("supplier", "Поставщик"), field("comment", "Комментарий")),
		table("fin_series", "Расписание", field("plan", "Платёж"), field("period", "Период"), field("every", "Интервал"), field("count", "Количество"), field("until", "До"), field("stop", "Окончание"), field("paused", "Пауза"), field("day", "День"), field("days", "Дни"), field("week", "Неделя"), field("weekday", "День-недели"), field("weekend", "Перенос")),
		table("fin_exceptions", "Исключение", field("origin", "Дата"), field("series", "Серия"), field("plan", "Платёж")),
		table("fin_payments", "Исполнение", date, money("amount", "Сумма"), field("account", "Счёт"), field("plan", "Платёж")),
		table("fin_adjustments", "Движение", date, money("amount", "Сумма"), field("account", "Счёт"), field("target", "Получатель"), field("comment", "Комментарий")),
		table("fin_files", "Вложение", name, field("plan", "Платёж"), field("series", "Серия")),
		// новый код chat: публичные реквизиты и состав документов договора
		table("work_statement_documents", "Ведомость объёмов работ", agreement, field("number", "Номер ведомости"), field("period", "Период"), field("workshop_name", "Цех"), field("block_name", "Блок"), field("position_label", "Позиция"), formatted("sheet", "Строки ведомости", "statementRows")),
		table("completed_work_acts", "Акт выполненных работ", agreement, field("number", "Номер акта"), field("period", "Период"),
			formatted("snapshot", "Ведомости", "actDocuments"), formatted("snapshot", "Разделы и работы", "actSections"), formatted("snapshot", "Материалы", "actMaterials"),
			formatted("snapshot", "Объект строительства", "act:construction"), formatted("snapshot", "Объект", "act:object"), formatted("snapshot", "Дата", "act:date"), formatted("snapshot", "Начало периода", "act:from"), formatted("snapshot", "Конец периода", "act:to"), formatted("snapshot", "Договор подряда", "act:contract"), formatted("snapshot", "Заказчик", "act:customer"),
			formatted("snapshot", "Стоимость человеко-часа", "act:rate"), formatted("snapshot", "Часы", "act:hours"), formatted("snapshot", "Стоимость работ", "act:labor"), formatted("snapshot", "Стоимость материалов", "act:material_total"), formatted("snapshot", "Итого", "act:total"), formatted("snapshot", "Подписанты", "actSigners")),
		table("transfer_acts", "Акт приёма-передачи", agreement, field("number", "Номер акта"), field("period", "Период"), date, field("contractor", "Исполнитель"), field("customer", "Заказчик"), field("basis", "Основание"), field("work_description", "Наименование работ"), field("contractor_signer", "Подпись исполнителя"), field("customer_signer", "Подпись заказчика"), formatted("sources", "Акты выполненных работ", "transferSources"), formatted("hours", "Часы", "hundredths"), money("labor", "Стоимость работ"), money("materials", "Материалы подрядчика"), money("vat", "НДС"), money("total", "Итого")),
		table("act_signer_settings", "Подписанты актов выполненных работ", agreement, formatted("signatures", "Подписанты", "signatureList")),
		table("transfer_signer_settings", "Подписанты актов приёма-передачи", agreement, field("contractor_signer", "Исполнитель"), field("customer_signer", "Заказчик")),
		table("agreements", "Договор",
 flag("is_office", "Офис"), // новый код chat: BRM-2
			name, field("short_name", "Краткое наименование"), field("number", "Номер договора"),
			field("customer", "Заказчик"), field("address", "Адрес"), field("price", "Стоимость, ₽"),
			field("date_end", "Дата окончания"), status),
		table("agreement_file_categories", "Категория документов", name, ref("parent_id", "Родитель", "agreement_file_categories"), field("priority", "Порядок")),
		table("agreement_files", "Документ договора", name, agreement, ref("category_id", "Категория", "agreement_file_categories"), field("document_date", "Дата документа"), comment, field("version", "Версия")),
		table("agreement_file_versions", "Версия документа", ref("file_id", "Документ", "agreement_files"), field("number", "Версия"), comment),
		table("agreement_contacts", "Контакт договора",
			agreement, field("full_name", "ФИО"), field("position", "Должность"),
			field("phones", "Телефоны"), field("emails", "Электронная почта"), comment),
		table("estimates", "Смета", name, agreement),
		table("materials", "Материал сметы",
			ref("estimate_id", "Смета", "estimates"), field("id_smeta", "Номер в смете"), name,
			field("type_unit", "Единица измерения"), field("quantity", "Количество"), field("price_smeta", "Сметная цена, ₽")),
		table("suplers", "Поставщик", name, field("link", "Ссылка"), flag("marketplace", "Маркетплейс"), field("phones", "Телефоны"), field("emails", "Электронная почта")),
		table("category_suppliers", "Категория поставщиков", name),
		table("supplier_categories", "Категория поставщика",
			ref("suplers_id", "Поставщик", "suplers"), ref("category_suppliers_id", "Категория", "category_suppliers")),
		table("manager_cards", "Контакт поставщика",
			ref("supplier_id", "Поставщик", "suplers"), field("full_name", "ФИО"),
			field("email", "Электронная почта"), field("phone_number", "Телефон")),
		table("orders", "Заказ",
			agreement, manager, field("message", "Текст заказа"), flag("status", "Статус заказа"),
			flag("manual", "Ручной ввод"), field("supplier_name", "Поставщик"), field("delivery_date", "Дата доставки"), field("recipient", "Получатель"),
			flag("is_paid", "Оплачен"), flag("cancelled", "Отменён"), field("attachment_id", "Вложение №"), comment),
		table("order_materials", "Товар заказа", order, ref("material_id", "Товар", "materials"),
			flag("received", "Получено"),
			field("item_name", "Наименование"), field("unit", "Ед. изм."), field("category", "Категория"), field("product_url", "Ссылка на товар"), field("delivery_date", "Дата доставки"),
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
			employee, ref("employee_specialization_id", "Специализация", "employee_specializations")),
		table("employee_document_groups", "Надкатегория документов", name, field("priority", "Приоритет")),
		table("category_employee_documents", "Категория документов",
			flag("has_expiry", "Есть срок действия"),
			field("category_name", "Наименование"), ref("group_id", "Надкатегория", "employee_document_groups")),
		table("employee_documents", "Документ сотрудника",
			employee, field("document_name", "Название документа"), flag("document_real", "Оригинал документа"),
			flag("caution", "Осторожно"),
			field("expires_on", "Действителен до"),
			ref("category_employee_document_id", "Категория", "category_employee_documents"), fileName, fileSize, mime, storedFile),
		table("stored_files", "Загруженный файл",
			field("original_name", "Имя файла"), field("size", "Размер файла, байт"), mime,
			field("uploaded_by", "Загрузил пользователь №"), field("kind", "Назначение файла")),
		table("users", "Пользователь", field("login", "Логин"), employee,
			ActivityField{Name: "password", Label: "Пароль", Hidden: true}),
		table("tasks", "Задача",
			field("message", "Текст задачи"), field("priority", "Приоритет"), flag("status", "Выполнена"),
			ref("from_user_id", "Автор", "users"), ref("to_user_id", "Исполнитель", "users"), field("due_date", "Срок выполнения"),
			field("completed_at", "Дата выполнения"), ref("completed_by_id", "Выполнил", "users")),
		table("task_assignees", "Исполнитель задачи", task, ref("user_id", "Исполнитель", "users")),
		table("task_attachments", "Вложение задачи", task, field("name", "Имя файла"), field("mime", "Тип файла"), storedFile),
		table("notifications", "Уведомление",
			field("recipient_id", "Получатель №"), task, field("actor_id", "Автор действия №"),
			field("actor_name", "Имя автора действия"), field("kind", "Вид уведомления"),
			field("task_message", "Текст задачи"), field("read_at", "Дата прочтения")),

		table("time_sheet_months", "Месячный табель",
			formatted("employee_shift_rates", "Ставки за смену", "change_only"),
			agreement, month, year, field("shift_hours", "Часы в смене"), money("absence_penalty_kopecks", "Штраф за прогул"),
			money("daily_allowance_kopecks", "Суточные за день"),
			ActivityField{Name: "daily_allowance_disabled_ids", Label: "Суточные отключены у сотрудников", Reference: "employee_cards", Format: "reference_list"},
			ActivityField{Name: "hidden_employee_ids", Label: "Скрытые сотрудники", Reference: "employee_cards", Format: "reference_list"}),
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
		table("expenses", "Расход", agreement, employee, field("name", "Назначение"), ref("category_id", "Категория", "expense_categories"), field("account", "Счёт"),
			field("expense_date", "Дата расхода"), field("price", "Сумма, ₽"), flag("is_reimbursed", "Возмещён")),

		table("tools", "Инструмент", name, agreement, employee, field("inv_number", "Инвентарный номер"),
			field("serial_number", "Серийный номер"), field("status", "Состояние"),
			field("usage_status", "Статус"), field("location", "Местонахождение"),
			field("inspection_date", "Дата проверки"), field("next_inspection_date", "Следующая проверка")),
		table("ppes", "СИЗ", name, agreement, employee, field("size", "Размер"), field("category", "Категория"), money("price_kopecks", "Цена")),
		table("consumable_categories", "Категория расходников", name),
		table("mtr_material_categories", "Категория материалов МТР", name),
		table("machineries", "Спецтехника", name, agreement, field("number", "Номер"), field("condition", "Состояние"), field("location", "Местонахождение"), field("comment", "Комментарий")),
		table("consumables", "Расходник", name, agreement, ref("category_id", "Категория", "consumable_categories"), field("added_date", "Дата добавления"), field("quantity", "Количество, шт.")),
		table("mtr_materials", "Материал МТР", name, agreement, ref("category_id", "Категория", "mtr_material_categories"), field("added_date", "Дата добавления"), field("quantity", "Количество, шт.")),

		table("measurement_units", "Единица измерения", name),
		table("agreement_workshops", "Цех", agreement, name, field("statement_signers", "Подписанты ведомости"), formatted("act_signers", "Подписанты актов выполненных работ", "signatureList")), // новый код chat
		table("agreement_work_blocks", "Блок", agreement, workshop, name),
		table("agreement_work_positions", "Позиция", agreement, block, field("number", "Номер позиции"), name),
		table("work_order_books", "Книга наряд-заданий", agreement, month, year),
		table("work_order_days", "День книги наряд-заданий", field("book_id", "Книга №"), date),
		table("work_order_shifts", "Смена", agreement, field("day_id", "День книги №"), workshop, field("number", "Номер смены")),
		table("work_order_guests", "Внештатный сотрудник смены", agreement, name),
		table("work_order_employees", "Сотрудник смены", shift, employee, employeeName, hours),
		table("work_order_tasks", "Работа в смене",
			field("report_name", "Наименование для ведомости"), ref("report_unit", "Единица ведомости", "measurement_units"),
			formatted("report_volume", "Объём для ведомости", "thousandths"),
			formatted("report_group", "Объединение записей", "change_only"),
			shift, name, block, ref("position_id", "Позиция", "agreement_work_positions"), unit, formatted("quantity_thousandths", "Объём", "thousandths"),
			formatted("quantity_hundredths", "Объём в прежнем формате", "hundredths"), hours,
			flag("hours_not_specified", "Часы не указаны"), flag("accounted", "Не учтена")),
		table("warehouse_materials", "Материал склада", agreement, workshop, name, unit,
			flag("is_contractor", "Материал подрядчика"), // новый код chat
			field("nomenclature_number", "Номенклатурный номер"), money("unit_price_kopecks", "Цена за единицу")),
		table("warehouse_receipts", "Приход материала", warehouseMaterial, date, quantity),
		table("work_order_materials", "Материал работы", ref("task_id", "Работа", "work_order_tasks"), warehouseMaterial, quantity),
	}
}

// --------- конец нового кода chat

