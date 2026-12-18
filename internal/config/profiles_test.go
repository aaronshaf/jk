package config

import (
	"testing"
)

func TestProfilesRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("JK_PROFILE", "")

	c1 := New("http://127.0.0.1:18081", "admin", "tok1")
	c2 := New("http://127.0.0.1:18082", "dev", "tok2")

	if err := WriteProfile("local", c1, true); err != nil {
		t.Fatalf("WriteProfile local: %v", err)
	}
	if err := WriteProfile("staging", c2, false); err != nil {
		t.Fatalf("WriteProfile staging: %v", err)
	}

	list, err := ListProfiles(nil)
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("len(list) = %d, want 2", len(list))
	}

	got, err := ReadProfile(nil, "")
	if err != nil || got.JenkinsURLValue != "http://127.0.0.1:18081" {
		t.Fatalf("default profile = %+v, err=%v", got, err)
	}

	gotStaging, err := ReadProfile(nil, "staging")
	if err != nil || gotStaging.JenkinsURLValue != "http://127.0.0.1:18082" {
		t.Fatalf("staging profile = %+v, err=%v", gotStaging, err)
	}

	if err := UseProfile("staging"); err != nil {
		t.Fatalf("UseProfile staging: %v", err)
	}
	gotDefault, err := ReadProfile(nil, "")
	if err != nil || gotDefault.JenkinsURLValue != "http://127.0.0.1:18082" {
		t.Fatalf("after UseProfile, default = %+v, err=%v", gotDefault, err)
	}

	t.Setenv("JK_PROFILE", "local")
	gotEnv, err := ReadProfile(nil, "")
	if err != nil || gotEnv.JenkinsURLValue != "http://127.0.0.1:18081" {
		t.Fatalf("JK_PROFILE override = %+v, err=%v", gotEnv, err)
	}

	if err := DeleteProfile("local"); err != nil {
		t.Fatalf("DeleteProfile local: %v", err)
	}
	list2, _ := ListProfiles(nil)
	if len(list2) != 1 || list2[0].Name != "staging" {
		t.Fatalf("after delete, list = %+v", list2)
	}
}
