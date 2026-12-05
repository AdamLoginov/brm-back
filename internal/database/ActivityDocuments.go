// новый код chat: значения печатных документов для истории изменений.
package database

import (
	"slices"
	"strings"
)

func documentActivitySQL(col, format string, schema map[string][]string) string {
	switch format {
	case "statementRows", "actDocuments", "actSections", "actMaterials", "transferSources", "actSigners", "signatureList":
	default:
		if !strings.HasPrefix(format, "act:") {
			return ""
		}
	}
	doc := "CASE WHEN json_valid(" + col + ") THEN " + col + " END"
	if key, ok := strings.CutPrefix(format, "act:"); ok {
		value := "json_extract(" + doc + ", '$." + key + "')"
		switch key {
		case "hours":
			return activityFieldSQL(value, "hundredths")
		case "rate", "material_total", "labor", "total":
			return activityFieldSQL(value, "kopecks")
		}
		return "CAST(" + value + " AS TEXT)"
	}
	lines := func(expr, path string) string {
		return "(SELECT group_concat(" + expr + ",char(10)) FROM json_each(" + doc + ", '" + path + "') AS j)"
	}
	hours := activityFieldSQL("json_extract(j.value,'$.hours')", "hundredths")
	price := func(key string) string { return activityFieldSQL("json_extract(j.value,'$."+key+"')", "kopecks") }
	switch format {
	case "statementRows":
		return "(SELECT group_concat(line,char(10)) FROM (SELECT (SELECT group_concat(value,' · ') FROM json_each(j.value) WHERE value <> '') AS line FROM json_each(" + doc + ") j WHERE j.key >= 13 AND json_extract(j.value,'$[0]') GLOB '[0-9]*' AND json_array_length(j.value)>=4 ORDER BY j.key))"
	case "actDocuments":
		if !slices.Contains(schema["work_statement_documents"], "number") {
			return lines("json_extract(j.value,'$.name')", "$.sections")
		}
		return lines("(SELECT '№ ' || d.number FROM main.work_statement_documents d WHERE d.id=json_extract(j.value,'$.document_id'))", "$.sections")
	case "actSections":
		return lines("json_extract(j.value,'$.name') || ' · ' || "+hours+" || ' ч · ' || coalesce((SELECT group_concat(value, ', ') FROM json_each(j.value,'$.works')),'')", "$.sections")
	case "actMaterials":
		qty := activityFieldSQL("json_extract(j.value,'$.quantity')", "thousandths")
		return lines("json_extract(j.value,'$.name') || ' · ' || coalesce(json_extract(j.value,'$.number'),'') || ' · ' || "+qty+" || ' ' || json_extract(j.value,'$.unit') || ' · ' || coalesce("+price("price")+",'—') || ' · ' || "+price("amount"), "$.materials")
	case "transferSources":
		return lines("'№ ' || json_extract(j.value,'$.number') || ' · ' || "+hours+" || ' ч · ' || "+price("rate")+" || '/ч · ' || "+price("labor"), "$")
	case "actSigners", "signatureList":
		path := "$"
		if format == "actSigners" {
			path = "$.signatures"
		}
		return "(SELECT group_concat(line,char(10)) FROM (SELECT CASE side.key WHEN 'passed' THEN 'Сдал' ELSE 'Принял' END || ' · ' || trim(coalesce(json_extract(person.value,'$.position'),'') || ' ' || coalesce(json_extract(person.value,'$.name'),'')) AS line FROM json_each(" + doc + ",'" + path + "') side,json_each(side.value) person WHERE side.key IN ('passed','accepted')))"
	}
	return ""
}
