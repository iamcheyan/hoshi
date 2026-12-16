package testutil

import (
	"testing"

	"golang.org/x/sys/windows"
)

// RequirePrivate checks the on-disk DACL, not Windows' synthetic Unix mode.
func RequirePrivate(t testing.TB, path string, dir bool) {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	flags := ""
	if dir {
		flags = "OICI"
	}
	want := "D:P(A;" + flags + ";FA;;;" + user.User.Sid.String() + ")"
	if sd.String() != want {
		t.Fatalf("%s: expected protected current-user-only DACL", path)
	}
}

func UnchangedPermissions(t testing.TB, path string) func() {
	t.Helper()
	dacl := func() string {
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		return sd.String()
	}
	before := dacl()
	return func() {
		t.Helper()
		if dacl() != before {
			t.Fatalf("permissions changed for %s", path)
		}
	}
}
