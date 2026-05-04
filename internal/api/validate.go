package api

import "strings"

func RequirePresent(field, value string, errs FieldErrors) {
	if strings.TrimSpace(value) == "" {
		errs[field] = "is required"
	}
}

func Validate(errs FieldErrors) error {
	if len(errs) == 0 {
		return nil
	}
	return errs
}
