package tool

import (
	"crypto/subtle"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

func PasswordTooLong(password string) bool { return len(password) > 72 }

func ValidatePassword(password string) error {
	if password == "" {
		return errors.New("密码不能为空")
	}
	if PasswordTooLong(password) {
		return errors.New("密码不能超过 72 字节")
	}
	return nil
}

func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func VerifyPassword(password, stored string) bool {
	if ValidatePassword(password) != nil {
		return false
	}
	if len(stored) == 32 {
		return subtle.ConstantTimeCompare([]byte(EncryptedPasswordMD5(password)), []byte(strings.ToLower(stored))) == 1
	}
	if !strings.HasPrefix(stored, "$2a$") && !strings.HasPrefix(stored, "$2b$") && !strings.HasPrefix(stored, "$2y$") {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) == nil
}

// 缺少账号或旧密码不匹配时也执行一次同等成本的 bcrypt 运算。
func EqualizePasswordTiming() {
	_, _ = bcrypt.GenerateFromPassword([]byte("login timing"), bcrypt.DefaultCost)
}
