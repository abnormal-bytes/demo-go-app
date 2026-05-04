package middleware

import "testing"

func TestShouldLogRequest(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{
			name: "root",
			path: "/",
			want: true,
		},
		{
			name: "page path",
			path: "/dashboard",
			want: true,
		},
		{
			name: "static asset",
			path: "/static/app.css",
			want: false,
		},
		{
			name: "well known metadata",
			path: "/.well-known/security.txt",
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldLogRequest(tt.path)
			if got != tt.want {
				t.Errorf("got %t; want %t", got, tt.want)
			}
		})
	}
}
