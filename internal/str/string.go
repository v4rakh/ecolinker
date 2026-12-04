package str

import (
	"strings"
)

// ValuesString concatenate all values of a map split by comma
func ValuesString(m map[string]string) string {
	values := make([]string, 0, len(m))
	for _, v := range m {
		values = append(values, v)
	}
	return strings.Join(values, ", ")
}

// FindInSlice finds value in a slice
func FindInSlice(slice []string, val string) bool {
	for _, item := range slice {
		if item == val {
			return true
		}
	}
	return false
}

// ToSlice converts an input slice to string slice
func ToSlice(input []interface{}) ([]string, bool) {
	output := make([]string, len(input))
	for i, v := range input {
		s, ok := v.(string)
		if !ok {
			return nil, false
		}
		output[i] = s
	}
	return output, true
}
