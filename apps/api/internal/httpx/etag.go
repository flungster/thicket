package httpx

import (
	"strconv"
	"strings"
)

// ETag formats a version as an ETag header value (specs/api.md §1.4).
func ETag(version int) *string {
	v := `"` + strconv.Itoa(version) + `"`
	return &v
}

// ParseIfMatch reads the version from an If-Match header: "7" or 7.
func ParseIfMatch(header string) (int, error) {
	n, err := strconv.Atoi(strings.Trim(strings.TrimSpace(header), `"`))
	if err != nil || n <= 0 {
		return 0, ValidationError(map[string]string{"If-Match": `must be the ETag version, e.g. "7"`})
	}
	return n, nil
}
