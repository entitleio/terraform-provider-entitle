package utils

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"
)

// GetEmailStringValue extracts a lower-cased email from an API value. Emails
// are plain strings in the generated client (the spec's format: email is
// removed, as the API returns values the email regex rejects); ~string also
// accepts openapi_types.Email.
// Trims any surrounding double quotes and escape characters.
func GetEmailStringValue[S ~string](email S) types.String {
	result := strings.Trim(string(email), `"`)
	result = strings.Trim(result, "\\\"")
	return TrimmedStringValue(strings.ToLower(result))
}

// GetNullableEmailStringValue is GetEmailStringValue for a nullable email;
// null or missing gives "".
func GetNullableEmailStringValue[S ~string](email nullable.Nullable[S]) types.String {
	v, err := email.Get()
	if err != nil {
		return TrimmedStringValue("")
	}

	return GetEmailStringValue(v)
}

// TrimPrefixSuffix is a function that trims double quotes and escape characters
// from the beginning and end of a string. It returns the trimmed string.
func TrimPrefixSuffix(s string) string {
	result := strings.TrimPrefix(s, `"`)
	result = strings.TrimSuffix(result, `"`)
	result = strings.TrimPrefix(result, "\\\"")
	result = strings.TrimSuffix(result, "\\\"")
	return result
}

// TrimmedStringValue is a function that trims double quotes and escape characters
// from the beginning and end of a string. It returns the trimmed hashicorp wrapped string.
func TrimmedStringValue(s string) types.String {
	return types.StringValue(TrimPrefixSuffix(s))
}

// StringSlicesEqualUnordered reports whether two string slices contain the same values (order-independent).
func StringSlicesEqualUnordered(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	counts := make(map[string]int, len(a))
	for _, v := range a {
		counts[v]++
	}
	for _, v := range b {
		counts[v]--
		if counts[v] < 0 {
			return false
		}
	}
	return true
}
