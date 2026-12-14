package app

import "testing"

// Reference value computed inside the Discourse container with
// Pbkdf2.hash_password("test-Pass1", "0123456789abcdef0123456789abcdef", 1000, "sha256").
func TestLegacyDiscoursePassword(t *testing.T) {
	h := "dpbkdf2$1000$0123456789abcdef0123456789abcdef$8b63eb1cbba432844d6f8219383b94856a282a2354fc0cb3175e5627d00d2391"
	if !checkPassword(h, "test-Pass1") {
		t.Fatal("correct password rejected")
	}
	for _, bad := range []string{"", "test-pass1", "test-Pass1 "} {
		if checkPassword(h, bad) {
			t.Fatalf("wrong password %q accepted", bad)
		}
	}
	if checkPassword("!", "x") || checkPassword("dpbkdf2$x$y$z", "x") {
		t.Fatal("malformed hash accepted")
	}
}
