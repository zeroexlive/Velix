package auth

import "testing"

func TestValidateNicknameAndAvatars(t *testing.T) {
	for _, ok := range []string{"", "  ", "Lucas", "trader_01", "نام مستعار", "a.b-c d"} {
		if _, err := ValidateNickname(ok); err != nil {
			t.Fatalf("nickname %q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"x", "this-nickname-is-way-too-long-x", "bad<script>", "a@b",
		"Velix Support", "admin", "official_01", "fuckyou", "line\nbreak",
	} {
		if _, err := ValidateNickname(bad); err == nil {
			t.Fatalf("nickname %q accepted", bad)
		}
	}
	if got, _ := ValidateNickname("  Lucas  "); got != "Lucas" {
		t.Fatalf("trim: %q", got)
	}
	for _, id := range PresetAvatars {
		if !ValidAvatarID(id) {
			t.Fatalf("preset %q invalid", id)
		}
	}
	for _, bad := range []string{"", "avatar-09", "custom-upload", "../etc/passwd", "avatar-1"} {
		if ValidAvatarID(bad) {
			t.Fatalf("avatar %q accepted", bad)
		}
	}
	if !ValidAvatarID(DefaultAvatarID) {
		t.Fatal("default avatar must be a preset")
	}
}
