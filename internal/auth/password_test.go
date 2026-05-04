package auth

import "testing"

func TestHashAndComparePassword(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}

	ok, err := ComparePassword(hash, "correct horse battery staple")
	if err != nil {
		t.Fatalf("ComparePassword() error = %v", err)
	}
	if !ok {
		t.Fatal("ComparePassword() = false; want true")
	}

	ok, err = ComparePassword(hash, "wrong password")
	if err != nil {
		t.Fatalf("ComparePassword() error = %v", err)
	}
	if ok {
		t.Fatal("ComparePassword() = true; want false")
	}
}
