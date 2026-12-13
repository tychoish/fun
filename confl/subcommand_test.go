package confl

import (
	"context"
	"flag"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tychoish/fun/assert"
)

// ── ParseCommandArgs: basic dispatch ─────────────────────────────────────────────

func Test_conflagureCmd_basic_dispatch(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Verbose  bool            `flag:"verbose" short:"v"`
		Deploy   testDeployCmd   `cmd:"deploy"   help:"deploy to target"`
		Rollback testRollbackCmd `cmd:"rollback" help:"roll back a release"`
	}

	tests := []struct {
		name       string
		args       []string
		wantTarget string
		wantForce  bool
		wantCmd    string
	}{
		{
			name:       "deploy subcommand",
			args:       []string{"deploy", "-target=prod"},
			wantTarget: "prod",
			wantCmd:    "deploy",
		},
		{
			name:      "rollback with force",
			args:      []string{"rollback", "-version=v1.2", "-force"},
			wantForce: true,
			wantCmd:   "rollback",
		},
		{
			name:       "global flag then deploy",
			args:       []string{"-verbose", "deploy", "-target=staging"},
			wantTarget: "staging",
			wantCmd:    "deploy",
		},
	}

	for tt := range slices.Values(tests) {
		t.Run(tt.name, func(t *testing.T) {
			var c cfg
			cmd, err := ParseCommandArgs(newTestFS(), &c, tt.args)
			assert.NotError(t, err)
			assert.True(t, cmd != nil)
			switch tt.wantCmd {
			case "deploy":
				_, ok := cmd.(*testDeployCmd)
				assert.True(t, ok)
				assert.Equal(t, c.Deploy.Target, tt.wantTarget)
			case "rollback":
				_, ok := cmd.(*testRollbackCmd)
				assert.True(t, ok)
				assert.Equal(t, c.Rollback.Force, tt.wantForce)
			}
		})
	}
}

func Test_conflagureCmd_no_subcommand_optional(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Verbose bool          `flag:"verbose"`
		Deploy  testDeployCmd `cmd:"deploy"`
	}

	var c cfg
	_, err := ParseCommandArgs(newTestFS(), &c, []string{"-verbose"})
	assert.ErrorIs(t, err, ErrDispatchNoSelection)
	assert.True(t, c.Verbose)
}

func Test_conflagureCmd_root_commander(t *testing.T) {
	t.Parallel()

	var c testRootCfg
	cmd, err := ParseCommandArgs(newTestFS(), &c, []string{"-verbose"})
	assert.NotError(t, err)
	assert.True(t, cmd != nil)
	_, ok := cmd.(*testRootCfg)
	assert.True(t, ok)
	assert.True(t, c.Verbose)
}

func Test_conflagureCmd_no_subcommand_named(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Deploy testDeployCmd `cmd:"deploy"`
	}

	var c cfg
	_, err := ParseCommandArgs(newTestFS(), &c, nil)
	assert.ErrorIs(t, err, ErrDispatchNoSelection)
}

func Test_conflagureCmd_unknown_subcommand(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Deploy testDeployCmd `cmd:"deploy"`
	}

	var c cfg
	_, err := ParseCommandArgs(newTestFS(), &c, []string{"bogus"})
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidInput)
}

func Test_conflagureCmd_subcommand_required_flag_missing(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Deploy testDeployCmd `cmd:"deploy"`
	}

	var c cfg
	_, err := ParseCommandArgs(newTestFS(), &c, []string{"deploy"})
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidInput)
}

func Test_conflagureCmd_subcommand_short_alias(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Deploy testDeployCmd `cmd:"deploy"`
	}

	var c cfg
	_, err := ParseCommandArgs(newTestFS(), &c, []string{"deploy", "-target=prod", "-n"})
	assert.NotError(t, err)
	assert.True(t, c.Deploy.DryRun)
}

func Test_conflagureCmd_conf_errors(t *testing.T) {
	t.Parallel()

	t.Run("nil conf", func(t *testing.T) {
		_, err := ParseCommandArgs(newTestFS(), nil, nil)
		assert.Error(t, err)
	})

	t.Run("non-pointer conf", func(t *testing.T) {
		type cfg struct{ X string }
		_, err := ParseCommandArgs(newTestFS(), cfg{}, nil)
		assert.Error(t, err)
	})
}

// ── ParseCommandArgs: usage closure ──────────────────────────────────────────────

func Test_conflagureCmd_usage_closure(t *testing.T) {
	t.Parallel()

	t.Run("with help and no-help subcommands", func(t *testing.T) {
		type cfg struct {
			Deploy   testDeployCmd   `cmd:"deploy"   help:"deploy to target"`
			Rollback testRollbackCmd `cmd:"rollback"`
		}
		fs := newTestFS()
		fs.SetOutput(io.Discard)
		var c cfg
		_, err := ParseCommandArgs(fs, &c, []string{"-unknown-flag"})
		assert.Error(t, err)
	})

	t.Run("nil origUsage", func(t *testing.T) {
		type cfg struct {
			Deploy testDeployCmd `cmd:"deploy" help:"deploy"`
		}
		fs := newTestFS()
		fs.Usage = nil
		fs.SetOutput(io.Discard)
		var c cfg
		_, err := ParseCommandArgs(fs, &c, []string{"-unknown-flag"})
		assert.Error(t, err)
	})

	t.Run("preset origUsage is called", func(t *testing.T) {
		type cfg struct {
			Deploy testDeployCmd `cmd:"deploy" help:"deploy"`
		}
		fs := newTestFS()
		fs.SetOutput(io.Discard)
		customUsageCalled := false
		fs.Usage = func() { customUsageCalled = true }
		var c cfg
		_, err := ParseCommandArgs(fs, &c, []string{"-unknown-flag"})
		assert.Error(t, err)
		assert.True(t, customUsageCalled)
	})
}

// ── ParseCommandArgs: error paths ────────────────────────────────────────────────

func Test_conflagureCmd_global_required_error(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Username string        `flag:"username" required:"true"`
		Deploy   testDeployCmd `cmd:"deploy"`
	}

	var c cfg
	_, err := ParseCommandArgs(newTestFS(), &c, nil)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidInput)
}

func Test_conflagureCmd_errors(t *testing.T) {
	t.Parallel()

	t.Run("collectSubcommands error", func(t *testing.T) {
		type cfg struct {
			Deploy testDeployCmd `cmd:"deploy" flag:"deploy"`
		}
		var c cfg
		_, err := ParseCommandArgs(newTestFS(), &c, nil)
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})

	t.Run("bindFlags error — invalid short flag", func(t *testing.T) {
		type cfg struct {
			Verbose bool          `flag:"verbose" short:"ab"` // short must be 1 char
			Deploy  testDeployCmd `cmd:"deploy"`
		}
		var c cfg
		_, err := ParseCommandArgs(newTestFS(), &c, nil)
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})

	t.Run("global required flag missing", func(t *testing.T) {
		type cfg struct {
			Username string        `flag:"username" required:"true"`
			Deploy   testDeployCmd `cmd:"deploy"`
		}
		var c cfg
		_, err := ParseCommandArgs(newTestFS(), &c, nil)
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidInput)
	})

	t.Run("subcommand parse error — unknown subcmd flag", func(t *testing.T) {
		type cfg struct {
			Deploy testDeployCmd `cmd:"deploy"`
		}
		fs := newTestFS()
		fs.SetOutput(io.Discard)
		var c cfg
		_, err := ParseCommandArgs(fs, &c, []string{"deploy", "-unknown-subcmd-flag"})
		assert.Error(t, err)
	})
}

// ── ParseCommandArgs: no commander ───────────────────────────────────────────────

func Test_conflagureCmd_no_commander(t *testing.T) {
	t.Parallel()

	type notCmd struct {
		Target string `flag:"target"`
	}
	type cfg struct {
		Deploy notCmd `cmd:"deploy"`
	}
	var c cfg
	_, err := ParseCommandArgs(newTestFS(), &c, nil)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

// ── ParseCommandArgs: nested subcommands ─────────────────────────────────────────

func Test_conflagureCmd_nested_subcommand(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Verbose bool                 `flag:"verbose"`
		Deploy  testCmdWithNestedCmd `cmd:"deploy"`
	}
	var c cfg
	cmd, err := ParseCommandArgs(newTestFS(), &c, []string{"deploy", "sub", "-target=prod"})
	assert.NotError(t, err)
	_, ok := cmd.(*testDeployCmd)
	assert.True(t, ok)
	assert.Equal(t, c.Deploy.Sub.Target, "prod")
}

// ── collectSubcommands ────────────────────────────────────────────────────────

func Test_collectSubcommands_errors(t *testing.T) {
	t.Parallel()

	t.Run("field with both flag: and cmd: tags", func(t *testing.T) {
		type cfg struct {
			Deploy testDeployCmd `cmd:"deploy" flag:"deploy"`
		}
		var c cfg
		_, err := collectSubcommands(reflectVal(&c), newTestFS())
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})

	t.Run("unexported cmd: field", func(t *testing.T) {
		type cfg struct {
			deploy testDeployCmd `cmd:"deploy"` //nolint:unused
		}
		var c cfg
		_, err := collectSubcommands(reflectVal(&c), newTestFS())
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})

	t.Run("non-struct cmd: field", func(t *testing.T) {
		type cfg struct {
			Deploy string `cmd:"deploy"`
		}
		var c cfg
		_, err := collectSubcommands(reflectVal(&c), newTestFS())
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})

	t.Run("non-Commander struct is accepted by collectSubcommands", func(t *testing.T) {
		type notCmd struct {
			Target string `flag:"target"`
		}
		type cfg struct {
			Deploy notCmd `cmd:"deploy"`
		}
		var c cfg
		entries, err := collectSubcommands(reflectVal(&c), newTestFS())
		assert.NotError(t, err)
		assert.Equal(t, len(entries), 2) // deploy and help
	})
}

func Test_collectSubcommands_nested_cmd(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Deploy testCmdWithNestedCmd `cmd:"deploy"`
	}
	var c cfg
	entries, err := collectSubcommands(reflectVal(&c), newTestFS())
	assert.NotError(t, err)
	assert.Equal(t, len(entries), 2) // deploy and help
	assert.Equal(t, entries[0].name, "deploy")
}

func Test_collectSubcommands_bindflags_err(t *testing.T) {
	t.Parallel()

	type badSub struct {
		//nolint:unused
		secret string `flag:"secret"` //nolint:structcheck
	}
	type cfg struct {
		Deploy badSub `cmd:"deploy"`
	}
	var c cfg
	_, err := collectSubcommands(reflectVal(&c), newTestFS())
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

// ── validateCommanders ────────────────────────────────────────────────────────

func Test_validateCommanders_inner_collectSubcommands_err(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Deploy testRestAndCmdSub `cmd:"deploy"`
	}
	var c cfg
	entries, err := collectSubcommands(reflectVal(&c), newTestFS())
	assert.NotError(t, err)
	err = validateCommanders(entries)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func Test_validateCommanders_recursive_err(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Mid testL2WithDeepBadSub `cmd:"mid"`
	}
	var c cfg
	_, err := ParseCommandArgs(newTestFS(), &c, nil)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

// ── dispatch ──────────────────────────────────────────────────────────────────

func Test_dispatch_conf_errors(t *testing.T) {
	t.Parallel()

	t.Run("nil conf", func(t *testing.T) {
		_, err := DispatchArgs(newTestFS(), nil, nil)
		assert.Error(t, err)
	})

	t.Run("non-pointer conf", func(t *testing.T) {
		type cfg struct{ X string }
		_, err := DispatchArgs(newTestFS(), cfg{}, nil)
		assert.Error(t, err)
	})

	t.Run("no subcommands returns ErrDispatchNoSelection", func(t *testing.T) {
		type cfg struct {
			X string `flag:"x"`
		}
		var c cfg
		_, err := DispatchArgs(newTestFS(), &c, nil)
		assert.ErrorIs(t, err, ErrDispatchNoSelection)
	})
}

func Test_dispatch_errors(t *testing.T) {
	t.Parallel()

	t.Run("collectSubcommands error", func(t *testing.T) {
		type cfg struct {
			Deploy testDeployCmd `cmd:"deploy" flag:"deploy"`
		}
		var c cfg
		_, err := DispatchArgs(newTestFS(), &c, nil)
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})

	t.Run("global parse error — unknown flag", func(t *testing.T) {
		type sub struct {
			X string `flag:"x"`
		}
		type cfg struct {
			Deploy sub `cmd:"deploy"`
		}
		var c cfg
		fs := newTestFS()
		fs.SetOutput(io.Discard)
		_, err := DispatchArgs(fs, &c, []string{"-no-such-flag"})
		assert.Error(t, err)
	})

	t.Run("unknown subcommand", func(t *testing.T) {
		type sub struct {
			X string `flag:"x"`
		}
		type cfg struct {
			Deploy sub `cmd:"deploy"`
		}
		var c cfg
		_, err := DispatchArgs(newTestFS(), &c, []string{"nosuchcmd"})
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidInput)
	})
}

// ── selectSubcommand: error paths ─────────────────────────────────────────────

func Test_selectSubcommand_inner_collectSubcommands_err(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Deploy testFlagAndCmdField `cmd:"deploy"`
	}
	var c cfg
	_, err := DispatchArgs(newTestFS(), &c, []string{"deploy"})
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func Test_selectSubcommand_recursive_unknown_subcommand(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Deploy testCmdWithNestedCmd `cmd:"deploy"`
	}
	var c cfg
	_, err := DispatchArgs(newTestFS(), &c, []string{"deploy", "bogus"})
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidInput)
}

// ── tryCastCommander ──────────────────────────────────────────────────────────

func Test_tryCastCommander(t *testing.T) {
	t.Parallel()

	t.Run("implements Commander returns it", func(t *testing.T) {
		var d testDeployCmd
		cmd, err := tryCastCommander(&d)
		assert.NotError(t, err)
		assert.True(t, cmd != nil)
		_, ok := cmd.(*testDeployCmd)
		assert.True(t, ok)
	})

	t.Run("does not implement Commander returns ErrInvalidSpecification", func(t *testing.T) {
		type plain struct{ X string }
		_, err := tryCastCommander(&plain{})
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})
}

// ── help subcommand ───────────────────────────────────────────────────────────

type testGroupCmd struct {
	Name string        `flag:"name" help:"group name"`
	Sub  testDeployCmd `cmd:"sub"`
}

func (testGroupCmd) Run(context.Context) error { return nil }

// runCommand parses args under a flag set named name, runs the selected
// command, and returns what it wrote and its error.
func runCommand(t *testing.T, name string, conf any, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(&out)
	cmd, err := ParseCommandArgs(fs, conf, args)
	assert.NotError(t, err)
	err = cmd.Run(t.Context())
	return out.String(), err
}

func Test_help_subcommand(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Verbose  bool            `flag:"verbose" help:"chatty output"`
		Deploy   testDeployCmd   `cmd:"deploy"   help:"deploy to target"`
		Rollback testRollbackCmd `cmd:"rollback" help:"roll back a release"`
	}

	tests := []struct {
		name    string
		args    []string
		want    []string
		notWant []string
	}{
		{
			name:    "every subcommand, each under a heading",
			args:    []string{"help"},
			want:    []string{"Usage of prog:", "-verbose", "Subcommands:", "  help ", "\n## deploy\n", "-target", "\n## rollback\n", "-version"},
			notWant: []string{"## help"},
		},
		{
			name:    "one subcommand",
			args:    []string{"help", "deploy"},
			want:    []string{"Usage of prog deploy:", "-target"},
			notWant: []string{"## ", "-verbose", "-version"},
		},
		{
			name: "after global flags",
			args: []string{"-verbose", "help", "rollback"},
			want: []string{"-version"},
		},
		{
			name: "help about help",
			args: []string{"help", "help"},
			want: []string{"Usage of prog help:"},
		},
	}
	for tt := range slices.Values(tests) {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runCommand(t, "/tmp/go-build123/b001/exe/prog", &cfg{}, tt.args...)
			assert.NotError(t, err)
			for want := range slices.Values(tt.want) {
				assert.True(t, strings.Contains(out, want))
			}
			for bad := range slices.Values(tt.notWant) {
				assert.True(t, !strings.Contains(out, bad))
			}
			assert.True(t, !strings.Contains(out, "/tmp"))
		})
	}

	t.Run("unknown subcommand", func(t *testing.T) {
		_, err := runCommand(t, "prog", &cfg{}, "help", "nope")
		assert.ErrorIs(t, err, ErrInvalidInput)
	})
}

func Test_help_subcommand_user_defined(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Help testDeployCmd `cmd:"help"`
	}
	var c cfg
	cmd, err := ParseCommandArgs(newTestFS(), &c, []string{"help", "-target=x"})
	assert.NotError(t, err)
	_, ok := cmd.(*testDeployCmd)
	assert.True(t, ok)
	assert.Equal(t, c.Help.Target, "x")
}

func Test_help_subcommand_absent_without_subcommands(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Verbose bool `flag:"verbose"`
	}
	entries, err := collectSubcommands(reflectVal(&cfg{}), newTestFS())
	assert.NotError(t, err)
	assert.Equal(t, len(entries), 0)
	_, err = DispatchArgs(newTestFS(), &cfg{}, []string{"help"})
	assert.ErrorIs(t, err, ErrDispatchNoSelection)
}

func Test_help_subcommand_nested(t *testing.T) {
	t.Parallel()

	type cfg struct {
		Group testGroupCmd `cmd:"group" help:"a group"`
	}
	tests := []struct {
		args []string
		want []string
	}{
		{[]string{"help"}, []string{"\n## group\n", "-name", "\n## group sub\n", "-target"}},
		{[]string{"help", "group"}, []string{"Usage of prog group:", "-name"}},
		{[]string{"help", "group", "sub"}, []string{"Usage of prog group sub:", "-target"}},
		{[]string{"group", "help"}, []string{"Usage of prog group:", "-name", "Subcommands:", "\n## sub\n", "-target"}},
		{[]string{"group", "help", "sub"}, []string{"Usage of prog group sub:", "-target"}},
	}
	for tt := range slices.Values(tests) {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			out, err := runCommand(t, "prog", &cfg{}, tt.args...)
			assert.NotError(t, err)
			for want := range slices.Values(tt.want) {
				assert.True(t, strings.Contains(out, want))
			}
		})
	}

	_, err := runCommand(t, "prog", &cfg{}, "help", "group", "nope")
	assert.ErrorIs(t, err, ErrInvalidInput)
}

// dispatch does not validate nested specifications, so help meets them.
func Test_help_subcommand_invalid_nested_specification(t *testing.T) {
	t.Parallel()

	type group struct {
		Bad int `cmd:"bad"`
	}
	type mid struct {
		Bad int `cmd:"bad"`
	}
	type deep struct {
		Mid mid `cmd:"mid"`
	}
	type shallowCfg struct {
		Group group `cmd:"group"`
	}
	type deepCfg struct {
		Deep deep `cmd:"deep"`
	}
	tests := []struct {
		conf any
		args []string
	}{
		{&shallowCfg{}, []string{"help"}},
		{&shallowCfg{}, []string{"help", "group", "bad"}},
		{&deepCfg{}, []string{"help"}},
	}
	for tt := range slices.Values(tests) {
		fs := newTestFS()
		fs.SetOutput(io.Discard)
		cmd, err := DispatchArgs(fs, tt.conf, tt.args)
		assert.NotError(t, err)
		err = cmd.(Commander).Run(t.Context())
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	}
}

// ── aliases, Subcommander, nested help, explicit parsing ─────────────────────.
type extraLeaf struct {
	Target string `flag:"target"`
}

func (*extraLeaf) Run(context.Context) error { return nil }

type extraMid struct {
	Name string    `flag:"name"   help:"mid name"`
	Leaf extraLeaf `alias:"l, lf" cmd:"leaf"      help:"the leaf"`
}

func (*extraMid) Run(context.Context) error { return nil }

type extraTop struct {
	Mid extraMid `alias:"m" cmd:"mid" help:"the mid"`
}

func captureFS(name string, eh flag.ErrorHandling) (*flag.FlagSet, *strings.Builder) {
	var out strings.Builder
	fs := flag.NewFlagSet(name, eh)
	fs.SetOutput(&out)
	return fs, &out
}

func Test_ParseCommandArgs_help_returns_ErrHelp(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"-help"}, {"mid", "-help"}, {"mid", "leaf", "-help"}} {
		fs, _ := captureFS("prog", flag.ContinueOnError)
		_, err := ParseCommandArgs(fs, &extraTop{}, args)
		assert.ErrorIs(t, err, flag.ErrHelp)
		fs, _ = captureFS("prog", flag.ContinueOnError)
		_, err = DispatchArgs(fs, &extraTop{}, args)
		assert.ErrorIs(t, err, flag.ErrHelp)
	}
}

func Test_ParseCommandArgs_concurrent(t *testing.T) {
	t.Parallel()
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			var c extraTop
			fs, _ := captureFS("prog", flag.ContinueOnError)
			cmd, err := ParseCommandArgs(fs, &c, []string{"m", "lf", "-target=x"})
			assert.NotError(t, err)
			assert.Equal(t, cmd.(*extraLeaf).Target, "x")
		})
	}
	wg.Wait()
}

func Test_nested_usage_lists_children(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"mid", "-help"}, {"help", "mid"}, {"m", "-help"}} {
		fs, out := captureFS("prog", flag.ContinueOnError)
		cmd, err := ParseCommandArgs(fs, &extraTop{}, args)
		if err == nil {
			assert.NotError(t, cmd.Run(t.Context()))
		}
		got := out.String()
		for _, want := range []string{"Usage of prog mid:", "-name", "Subcommands:", "leaf (l, lf)", "the leaf"} {
			assert.True(t, strings.Contains(got, want))
		}
	}
	// three levels
	type deep struct {
		Top extraTop `cmd:"top"`
	}
	fs, out := captureFS("prog", flag.ContinueOnError)
	_, err := ParseCommandArgs(fs, &deep{}, []string{"top", "mid", "-help"})
	assert.ErrorIs(t, err, flag.ErrHelp)
	assert.True(t, strings.Contains(out.String(), "leaf (l, lf)"))
	fs, out = captureFS("prog", flag.ContinueOnError)
	_, err = ParseCommandArgs(fs, &deep{}, []string{"top", "-help"})
	assert.ErrorIs(t, err, flag.ErrHelp)
	assert.True(t, strings.Contains(out.String(), "mid (m)"))
}

func Test_aliases_resolve(t *testing.T) {
	t.Parallel()
	fs, _ := captureFS("prog", flag.ContinueOnError)
	cmd, err := ParseCommandArgs(fs, &extraTop{}, []string{"m", "l", "-target=y"})
	assert.NotError(t, err)
	assert.Equal(t, cmd.(*extraLeaf).Target, "y")

	fs, out := captureFS("prog", flag.ContinueOnError)
	cmd, err = ParseCommandArgs(fs, &extraTop{}, []string{"help", "m"})
	assert.NotError(t, err)
	assert.NotError(t, cmd.Run(t.Context()))
	assert.True(t, strings.Contains(out.String(), "Usage of prog mid:"))
}

type extraDyn struct {
	Verbose bool      `flag:"verbose"`
	Static  extraLeaf `cmd:"static"`
	spec    []SubcommandSpec
}

func (*extraDyn) Run(context.Context) error       { return nil }
func (d *extraDyn) Subcommands() []SubcommandSpec { return d.spec }
func (*extraDyn) CommandAliases() map[string]string {
	return map[string]string{"st": "static", "d": "dyn"}
}

func Test_Subcommander_mixed(t *testing.T) {
	t.Parallel()
	dyn := &extraLeaf{}
	c := &extraDyn{spec: []SubcommandSpec{{Name: "dyn", Help: "dynamic", Aliases: []string{"dd"}, Cmd: dyn}}}
	fs, _ := captureFS("prog", flag.ContinueOnError)
	cmd, err := ParseCommandArgs(fs, c, []string{"dd", "-target=z"})
	assert.NotError(t, err)
	assert.True(t, cmd == Commander(dyn))
	assert.Equal(t, dyn.Target, "z")

	fs, _ = captureFS("prog", flag.ContinueOnError)
	cmd, err = ParseCommandArgs(fs, c, []string{"st", "-target=q"})
	assert.NotError(t, err)
	assert.Equal(t, cmd.(*extraLeaf).Target, "q")

	fs, out := captureFS("prog", flag.ContinueOnError)
	_, err = ParseCommandArgs(fs, c, []string{"-help"})
	assert.ErrorIs(t, err, flag.ErrHelp)
	assert.True(t, strings.Contains(out.String(), "dyn (dd, d)"))
	assert.NotError(t, Validate(c))
}

// extraPlain supplies dynamic subcommands and has no AliasResolver.
type extraPlain struct {
	spec []SubcommandSpec
}

func (*extraPlain) Run(context.Context) error       { return nil }
func (p *extraPlain) Subcommands() []SubcommandSpec { return p.spec }

// extraAliased maps aliases to targets.
type extraAliased struct {
	Static  extraLeaf `cmd:"static"`
	aliases map[string]string
}

func (*extraAliased) Run(context.Context) error           { return nil }
func (a *extraAliased) CommandAliases() map[string]string { return a.aliases }

func Test_subcommandDefs_runtime_errors(t *testing.T) {
	t.Parallel()
	type aliasNoCmd struct {
		X int `alias:"y" flag:"x"`
	}
	type flagAndCmd struct {
		A extraLeaf `cmd:"a" flag:"a"`
	}
	type notStruct struct {
		A int `cmd:"a"`
	}
	type unexported struct {
		a extraLeaf `cmd:"a"`
	}
	for name, cfg := range map[string]any{
		"alias without cmd": &aliasNoCmd{},
		"flag and cmd":      &flagAndCmd{},
		"not a struct":      &notStruct{},
		"unexported":        &unexported{},
		"rest and cmd":      &extraRest{},
	} {
		t.Run(name, func(t *testing.T) {
			fs, _ := captureFS("prog", flag.ContinueOnError)
			_, err := DispatchArgs(fs, cfg, nil)
			assert.ErrorIs(t, err, ErrInvalidSpecification)
			fs, _ = captureFS("prog", flag.ContinueOnError)
			_, err = ParseCommandArgs(fs, cfg, nil)
			assert.ErrorIs(t, err, ErrInvalidSpecification)
		})
	}
	// spec Cmd that is not a Commander is rejected by ParseCommandArgs.
	fs, _ := captureFS("prog", flag.ContinueOnError)
	_, err := ParseCommandArgs(fs, &extraPlain{spec: []SubcommandSpec{{Name: "n", Cmd: extraNoRun{}}}}, nil)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

type extraNoRun struct{}

func (extraNoRun) Run(context.Context) error { return nil }

func Test_spec_aliases_are_trimmed(t *testing.T) {
	t.Parallel()
	c := &extraPlain{spec: []SubcommandSpec{{Name: "n", Aliases: []string{" a ", "", "  "}, Cmd: &extraLeaf{}}}}
	fs, _ := captureFS("prog", flag.ContinueOnError)
	cmd, err := ParseCommandArgs(fs, c, []string{"a", "-target=t"})
	assert.NotError(t, err)
	assert.Equal(t, cmd.(*extraLeaf).Target, "t")
}

func Test_no_subcommand_and_unknown(t *testing.T) {
	t.Parallel()
	fs, _ := captureFS("prog", flag.ContinueOnError)
	_, err := DispatchArgs(fs, &extraTop{}, nil)
	assert.ErrorIs(t, err, ErrDispatchNoSelection)
	fs, _ = captureFS("prog", flag.ContinueOnError)
	_, err = DispatchArgs(fs, &extraTop{}, []string{"nope"})
	assert.ErrorIs(t, err, ErrInvalidInput)
	fs, _ = captureFS("prog", flag.ContinueOnError)
	_, err = DispatchArgs(fs, &extraTop{}, []string{"mid", "nope"})
	assert.ErrorIs(t, err, ErrInvalidInput) // mid has subcommands, so "nope" must name one
}

type extraValCmd struct{}

func (extraValCmd) Run(context.Context) error { return nil }

type extraBadCmd struct {
	X int `default:"nope" flag:"x"`
}

func (*extraBadCmd) Run(context.Context) error { return nil }

type extraRest struct {
	Rest []string `narg:"rest"`
}

func (*extraRest) Run(context.Context) error { return nil }
func (*extraRest) Subcommands() []SubcommandSpec {
	return []SubcommandSpec{{Name: "n", Cmd: &extraLeaf{}}}
}

type extraCycle struct{}

func (*extraCycle) Run(context.Context) error { return nil }
func (*extraCycle) Subcommands() []SubcommandSpec {
	return []SubcommandSpec{{Name: "again", Cmd: &extraCycle{}}}
}

func Test_Subcommander_cycle_is_bounded(t *testing.T) {
	t.Parallel()
	assert.ErrorIs(t, Validate(&extraCycle{}), ErrInvalidSpecification)
	fs, _ := captureFS("prog", flag.ContinueOnError)
	_, err := ParseCommandArgs(fs, &extraCycle{}, []string{"again"})
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func (*extraTop) Run(context.Context) error { return nil }

// dynGroup is a subcommand whose own subcommands are dynamic.
type dynGroup struct {
	Name string `flag:"name"`
	Leaf extraLeaf
}

func (*dynGroup) Run(context.Context) error { return nil }
func (g *dynGroup) Subcommands() []SubcommandSpec {
	return []SubcommandSpec{{Name: "inner", Help: "dynamic child", Aliases: []string{"in"}, Cmd: &g.Leaf}}
}

type dynParent struct {
	Group dynGroup `cmd:"group"`
}

func Test_nested_Subcommander(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"group", "-help"}, {"help", "group"}} {
		fs, out := captureFS("prog", flag.ContinueOnError)
		cmd, err := ParseCommandArgs(fs, &dynParent{}, args)
		if err == nil {
			assert.NotError(t, cmd.Run(t.Context()))
		}
		assert.True(t, strings.Contains(out.String(), "inner (in)"))
		assert.True(t, strings.Contains(out.String(), "dynamic child"))
	}

	c := &dynParent{}
	fs, _ := captureFS("prog", flag.ContinueOnError)
	cmd, err := ParseCommandArgs(fs, c, []string{"group", "-name=g", "in", "-target=t"})
	assert.NotError(t, err)
	assert.True(t, cmd == Commander(&c.Group.Leaf))
	assert.Equal(t, c.Group.Leaf.Target, "t")
	assert.Equal(t, c.Group.Name, "g")
	assert.NotError(t, Validate(&dynParent{}))

	fs, out := captureFS("prog", flag.ContinueOnError)
	cmd, err = ParseCommandArgs(fs, &dynParent{}, []string{"help"})
	assert.NotError(t, err)
	assert.NotError(t, cmd.Run(t.Context()))
	assert.True(t, strings.Contains(out.String(), "\n## group inner\n"))
}

// ── help exits only under flag.ExitOnError ────────────────────────────────────

const exitHelperEnv = "CONFL_EXIT_HELPER"

// Test_exitOnHelp_helper runs in a child process of Test_exitOnHelp, parsing
// the arguments in exitHelperEnv under ExitOnError. It never returns normally
// when help is requested; reaching the end means the process did not exit.
func Test_exitOnHelp_helper(t *testing.T) {
	args := strings.Fields(os.Getenv(exitHelperEnv))
	if len(args) == 0 {
		t.Skip("helper for Test_exitOnHelp")
	}
	fs := flag.NewFlagSet("prog", flag.ExitOnError)
	fs.SetOutput(io.Discard)
	_, err := DispatchArgs(fs, &extraTop{}, args)
	t.Fatalf("did not exit: %v", err)
}

func Test_exitOnHelp(t *testing.T) {
	t.Parallel()
	for _, args := range []string{"-help", "mid -help", "mid leaf -help"} {
		t.Run(args, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^Test_exitOnHelp_helper$")
			cmd.Env = append(os.Environ(), exitHelperEnv+"="+args)
			out, err := cmd.CombinedOutput()
			assert.NotError(t, err)
			assert.True(t, !strings.Contains(string(out), "did not exit"))
		})
	}
}

func Test_printSubcommands_aligns_help_past_long_labels(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	printSubcommands(&out, []subcommandEntry{
		{name: "execute", aliases: []string{"exec", "run"}, help: "execute target"},
		{name: "help", help: "print usage"},
		{name: "bare"},
	})
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	assert.Equal(t, lines[1], "  execute (exec, run) execute target")
	assert.Equal(t, lines[2], "  help                print usage")
	assert.Equal(t, lines[3], "  bare")
}
