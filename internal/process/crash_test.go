package process

import "testing"

func TestCrashReason(t *testing.T) {
	tests := []struct{ name, log, want string }{
		{"node", "listening\n/app/config.js:3\n    throw new Error('STRIPE_KEY is not set')\n    ^\n\nError: STRIPE_KEY is not set\n    at loadConfig (/app/config.js:3:9)\n\nNode.js v22.1.0\n=== Process exited unexpectedly, restarting in 1s (attempt 1/5) ===\n", "Error: STRIPE_KEY is not set"},
		{"python", "Traceback (most recent call last):\n  File \"app.py\", line 4, in <module>\n    key = os.environ['API_KEY']\nKeyError: 'API_KEY'\n", "KeyError: 'API_KEY'"},
		{"go, colored", "\x1b[31mpanic: runtime error: index out of range\x1b[0m\n\ngoroutine 1 [running]:\n", "panic: runtime error: index out of range"},
		{"no error text", "starting\nbye\n", "bye"},
		{"only our own lines", "=== Starting on port 4001 ===\n", ""},
	}
	for _, tt := range tests {
		if got := crashReason(tt.log); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestMissingEnv(t *testing.T) {
	tests := map[string]string{
		"Error: STRIPE_KEY is not set":                          "STRIPE_KEY",
		"KeyError: 'API_KEY'":                                   "API_KEY",
		"Missing required environment variable: DATABASE_URL":   "DATABASE_URL",
		"Error: listen EADDRINUSE: address already in use :::1": "",
		"ERROR is not defined":                                  "",
		"ReferenceError: foo is not defined":                    "",
	}
	for reason, want := range tests {
		if got := MissingEnv(reason); got != want {
			t.Errorf("%q: got %q, want %q", reason, got, want)
		}
	}
}
