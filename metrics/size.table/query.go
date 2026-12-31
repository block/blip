// Copyright 2024 Block, Inc.

package sizetable

import (
	"strings"
)

func TableSizeQuery(set map[string]string) (string, []any, error) {
	query := "SELECT table_schema AS db, table_name as tbl, COALESCE(data_length + index_length, 0) AS tbl_size_bytes FROM information_schema.TABLES"
	var where string
	var params []any
	if include := set[OPT_INCLUDE]; include != "" {
		where, params = setWhere(strings.Split(set[OPT_INCLUDE], ","), true)
	} else {
		where, params = setWhere(strings.Split(set[OPT_EXCLUDE], ","), false)
	}
	return query + where, params, nil
}

func setWhere(tables []string, isInclude bool) (string, []any) {
	var where strings.Builder
	where.WriteString(" WHERE ")
	if !isInclude {
		where.WriteString("NOT ")
	}
	var params = make([]any, 0)
	for i, excludeTable := range tables {
		if strings.Contains(excludeTable, ".") {
			dbAndTable := strings.Split(excludeTable, ".")
			db := dbAndTable[0]
			table := dbAndTable[1]
			if table == "*" {
				where.WriteString("(table_schema = ?)")
				params = append(params, db)
			} else {
				where.WriteString("(table_schema = ? AND table_name = ?)")
				params = append(params, db, table)
			}
		} else {
			where.WriteString("(table_name = ?)")
			params = append(params, excludeTable)
		}
		if i != (len(tables) - 1) {
			if isInclude {
				where.WriteString(" OR ")
			} else {
				where.WriteString(" AND NOT ")
			}
		}
	}
	return where.String(), params
}
