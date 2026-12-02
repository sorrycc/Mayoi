package main

import "testing"

func TestPluginBaseURL(t *testing.T) {
	for _, tc := range []struct {
		dir, page, want string
	}{
		{"C:/Users/me/.mayoi/plugins/probe", ".", "file:///C:/Users/me/.mayoi/plugins/probe/"},
		{"/home/me/.mayoi/plugins/probe", ".", "file:///home/me/.mayoi/plugins/probe/"},
		{"/home/me/plugin", "pages", "file:///home/me/plugin/pages/"},
	} {
		if got := pluginBaseURL(tc.dir, tc.page); got != tc.want {
			t.Errorf("pluginBaseURL(%q, %q) = %q, want %q", tc.dir, tc.page, got, tc.want)
		}
	}
}
