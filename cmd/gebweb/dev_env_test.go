package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestDevChildEnvDefaultsGebwebEnvToDev(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"unset", []string{"PATH=/bin", "HOME=/h"}, []string{"PATH=/bin", "HOME=/h", "GEBWEB_ENV=dev"}},
		{"blank", []string{"GEBWEB_ENV=  ", "PATH=/bin"}, []string{"PATH=/bin", "GEBWEB_ENV=dev"}},
		{"explicit prod", []string{"GEBWEB_ENV=prod", "PATH=/bin"}, []string{"GEBWEB_ENV=prod", "PATH=/bin"}},
		{"explicit test", []string{"PATH=/bin", "GEBWEB_ENV=test"}, []string{"PATH=/bin", "GEBWEB_ENV=test"}},
		{"similar name untouched", []string{"GEBWEB_ENVIRONMENT=x"}, []string{"GEBWEB_ENVIRONMENT=x", "GEBWEB_ENV=dev"}},
	}
	for _, tc := range cases {
		got := devChildEnv(tc.in)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: devChildEnv(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
		if entry := envEntry(got, "GEBWEB_ENV"); entry != tc.want[indexOfEnv(tc.want)] {
			t.Errorf("%s: envEntry = %q", tc.name, entry)
		}
	}
}

func indexOfEnv(environ []string) int {
	for i, kv := range environ {
		if strings.HasPrefix(kv, "GEBWEB_ENV=") {
			return i
		}
	}
	return -1
}
