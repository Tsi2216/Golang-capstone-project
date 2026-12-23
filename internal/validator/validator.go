package validator

import (
	"regexp"
	"strings"
)

// Validator collects field-level validation errors so handlers return all
// input defects in a single 422 response.
type Validator struct {
	Errors map[string]string
}

// New returns an initialized Validator.
func New() *Validator {
	return &Validator{Errors: make(map[string]string)}
}

// Valid reports whether no validation errors have been recorded.
func (v *Validator) Valid() bool {
	return len(v.Errors) == 0
}

// AddError records an error for key if one is not already present.
func (v *Validator) AddError(key, message string) {
	if _, exists := v.Errors[key]; !exists {
		v.Errors[key] = message
	}
}

// Check adds an error for key when ok is false.
func (v *Validator) Check(ok bool, key, message string) {
	if !ok {
		v.AddError(key, message)
	}
}

// In reports whether value matches one of permittedValues.
func In[T comparable](value T, permittedValues ...T) bool {
	for _, item := range permittedValues {
		if value == item {
			return true
		}
	}
	return false
}

// Matches reports whether value matches the given regular expression.
func Matches(value string, rx *regexp.Regexp) bool {
	return rx.MatchString(value)
}

var ethiopianLocalRx = regexp.MustCompile(`^0(9|7)[0-9]{8}$`)

// NormalizeEthiopianPhone strips separators and converts +251 / 251 prefixes
// into canonical 10-digit local format (09xxxxxxxx or 07xxxxxxxx).
func NormalizeEthiopianPhone(raw string) (string, bool) {
	cleaned := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(raw))
	switch {
	case strings.HasPrefix(cleaned, "+251"):
		cleaned = "0" + strings.TrimPrefix(cleaned, "+251")
	case strings.HasPrefix(cleaned, "251") && len(cleaned) == 12:
		cleaned = "0" + strings.TrimPrefix(cleaned, "251")
	}
	if !ethiopianLocalRx.MatchString(cleaned) {
		return "", false
	}
	return cleaned, true
}
