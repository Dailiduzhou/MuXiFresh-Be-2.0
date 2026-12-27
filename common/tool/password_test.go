package tool

import (
	"strings"
	"testing"
)

func TestPasswordCompatibility(t *testing.T) {
	password := strings.Repeat("字", 24)
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"$2a$", "$2b$", "$2y$"} {
		if !VerifyPassword(password, prefix+hash[4:]) {
			t.Fatal(prefix)
		}
	}
	md5 := EncryptedPasswordMD5(password)
	if !VerifyPassword(password, md5) || VerifyPassword("wrong", md5) || VerifyPassword("wrong", hash) || VerifyPassword(password, "invalid") {
		t.Fatal("password mismatch")
	}
	for _, p := range []string{"", password + "x"} {
		if _, err := HashPassword(p); err == nil || VerifyPassword(p, hash) || VerifyPassword(p, EncryptedPasswordMD5(p)) {
			t.Fatal("accepted invalid password")
		}
	}
}

func TestRandStringBytes(t *testing.T) {
	for _, n := range []int{0, 1, 6, 256} {
		s := RandStringBytes(n)
		if len(s) != n || strings.Trim(s, letterBytes) != "" {
			t.Fatalf("invalid output for length %d", n)
		}
	}
}
