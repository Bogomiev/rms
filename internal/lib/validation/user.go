package validation

import (
	"strings"
	"unicode/utf8"
)

func Credentials(userToken, password string) []string {
	var messages []string
	if strings.TrimSpace(userToken) == "" || len(userToken) > 255 {
		messages = append(messages, "user_token must contain 1 to 255 bytes")
	}
	if len(password) < 1 || len(password) > 72 {
		messages = append(messages, "password must contain 1 to 72 bytes")
	}
	return messages
}
// NewUser checks a new user or a new PIN of a user (the same for admins).
func NewUser(userToken, name, password string, isAdmin bool) []string {
	messages := Credentials(userToken, password)
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 255 {
		messages = append(messages, "name must contain 1 to 255 characters")
	}
	if !IsPIN(password) {
		messages = append(messages, "PIN must contain exactly 5 digits")
	}
	return messages
}

// PINLength is the length of a PIN: the login screen of the store takes 5 digits.
const PINLength = 5

// IsPIN tells whether a new PIN of a user is 5 digits. Logging in still accepts the passwords set before.
func IsPIN(pin string) bool {
	return len(pin) == PINLength && strings.Trim(pin, "0123456789") == ""
}
