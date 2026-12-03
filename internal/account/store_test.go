package account

import "testing"

func TestPasswordHashVerification(t *testing.T) {
	salt, hash, err := passwordHash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !verifyPassword("correct horse battery staple", salt, hash) {
		t.Fatal("expected the original password to verify")
	}
	if verifyPassword("incorrect password", salt, hash) {
		t.Fatal("expected an incorrect password not to verify")
	}
}
