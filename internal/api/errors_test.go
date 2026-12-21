package api

import "testing"

func TestFieldErrorsDescribeEveryField(t *testing.T) {
	if got := (FieldErrors{}).Error(); got != "validation failed" {
		t.Fatalf("empty = %q", got)
	}
	got := FieldErrors{"name": "required"}.Error()
	if got != "validation failed: name=required" {
		t.Fatalf("Error() = %q", got)
	}
}
