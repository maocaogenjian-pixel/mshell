package localterminal

import (
	"reflect"
	"testing"
)

func TestShellConfiguration(t *testing.T) {
	tests := []struct {
		name     string
		wantArgs []string
		wantEnv  []string
	}{
		{"zsh", []string{"-f", "-i"}, []string{"PS1=[%n@%m ~]%# ", "PROMPT_EOL_MARK="}},
		{"bash", []string{"--noprofile", "--norc", "-i"}, []string{`PS1=[\u@\h \W]\$ `}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args, environment := shellConfiguration(test.name)
			if !reflect.DeepEqual(args, test.wantArgs) || !reflect.DeepEqual(environment, test.wantEnv) {
				t.Fatalf("got args=%q env=%q", args, environment)
			}
		})
	}
}
