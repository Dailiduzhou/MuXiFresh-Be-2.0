package main

import (
	"slices"
	"strings"
	"testing"
)

func TestSelectServices(t *testing.T) {
	t.Chdir("../..")
	t.Setenv("GOPROXY", "off")
	for _, tc := range []struct {
		file string
		want []string
	}{
		{"app/userauth/model/userinfomodel.go", []string{"form", "review", "schedule", "task", "test", "user", "userauth"}},
		{"app/gateway/gateway.go", []string{"gateway"}},
		{"app/gateway/Dockerfile\x00app/intro/start.sh", []string{"gateway", "intro"}},
		{"common/tool/email.go", services},
		{"go.mod", services},
		{"go.sum", services},
		{".github/workflows/deploy.yaml", services},
		{"deploy/script/select-services.go", services},
		{"README.md", []string{}},
	} {
		got, err := selectServices("", strings.NewReader(tc.file+"\x00"))
		if err != nil || !slices.Equal(got, tc.want) || got == nil {
			t.Errorf("%q: got %v, %v, want %v", tc.file, got, err, tc.want)
		}
	}
}

func TestManualServices(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"all", services}, {"user, form,user", []string{"form", "user"}}, {"unlisted", nil}, {"form,", nil}, {"all,form", nil},
	} {
		got, err := selectServices(tc.input, nil)
		if (err != nil) != (tc.want == nil) || !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %v, %v", tc.input, got, err)
		}
	}
}
