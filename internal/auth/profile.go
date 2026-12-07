package auth

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PresetAvatars is the fixed allowlist of pre-provided avatars.
// Customers choose one of these only; there is no avatar upload.
// The SVG files live in web/shared/assets/avatars/<id>.svg.
var PresetAvatars = []string{
	"avatar-01", "avatar-02", "avatar-03", "avatar-04",
	"avatar-05", "avatar-06", "avatar-07", "avatar-08",
}

// DefaultAvatarID is assigned to every new customer account.
const DefaultAvatarID = "avatar-01"

func ValidAvatarID(id string) bool {
	for _, a := range PresetAvatars {
		if a == id {
			return true
		}
	}
	return false
}

// reservedNicknameWords block basic impersonation of the platform/staff.
var reservedNicknameWords = []string{
	"velix", "admin", "administrator", "support", "official",
	"moderator", "staff", "system", "security", "custodium", "ourbit",
}

// basicProfanity is a small starter list, not a moderation system.
var basicProfanity = []string{
	"fuck", "shit", "bitch", "asshole", "bastard", "dickhead",
}

// ValidateNickname checks an optional display nickname. Empty clears
// it. Nicknames are display-only and NON-unique (documented decision):
// they never replace the 10-digit UID for transfers or referral
// verification, so duplicates cannot cause misdirected funds.
// Rules: 2-24 runes, letters/digits/space/_/-/. only, no leading or
// trailing space, no reserved/impersonation or profanity words.
func ValidateNickname(nickname string) (string, error) {
	nickname = strings.TrimSpace(nickname)
	if nickname == "" {
		return "", nil
	}
	if n := utf8.RuneCountInString(nickname); n < 2 || n > 24 {
		return "", fmt.Errorf("%w: nickname must be 2-24 characters", ErrValidation)
	}
	for _, r := range nickname {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '_' || r == '-' || r == '.' {
			continue
		}
		return "", fmt.Errorf("%w: nickname has invalid characters", ErrValidation)
	}
	lower := strings.ToLower(nickname)
	for _, w := range append(append([]string{}, reservedNicknameWords...), basicProfanity...) {
		if strings.Contains(lower, w) {
			return "", fmt.Errorf("%w: nickname is reserved or not allowed", ErrValidation)
		}
	}
	return nickname, nil
}
