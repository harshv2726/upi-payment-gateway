package common

import (
	"fmt"
	"strings"
)

var DBDriver = "postgres"

// Rebind converts `?` placeholders to the active driver's placeholder style.
func Rebind(query string) string {
	var builder strings.Builder
	index := 1
	for _, ch := range query {
		if ch == '?' {
			builder.WriteString(fmt.Sprintf("$%d", index))
			index++
			continue
		}
		builder.WriteRune(ch)
	}

	return builder.String()
}

// InsertIgnoreClause returns the driver-specific conflict handling suffix.
func InsertIgnoreClause(conflictTarget string) string {
	if conflictTarget != "" {
		return " ON CONFLICT (" + conflictTarget + ") DO NOTHING"
	}
	return " ON CONFLICT DO NOTHING"
}
