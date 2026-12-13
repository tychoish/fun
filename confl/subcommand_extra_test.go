package confl

import (
	"context"
	"flag"
	"strings"
	"sync"
	"testing"

	"github.com/tychoish/fun/assert"
)

type extraLeaf struct {
	Target string `flag:"target"`
}

func (*extraLeaf) Run(context.Context) error { return nil }

type extraMid struct {
	Name string    `flag:"name" help:"mid name"`
	Leaf extraLeaf `cmd:"leaf" alias:"l, lf" help:"the leaf"`
}

func (*extraMid) Run(context.Context) error { return nil }

type extraTop struct {
	Mid extraMid `cmd:"mid" alias:"m" help:"the mid"`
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

func Test_Validate_alias_and_spec_errors(t *testing.T) {
	t.Parallel()
	type badTag struct {
		X int `flag:"x" alias:"y"`
	}
	type emptyAlias struct {
		A extraLeaf `cmd:"a" alias:"b,"`
	}
	type collide struct {
		A extraLeaf `cmd:"a" alias:"b"`
		B extraLeaf `cmd:"b"`
	}
	type dupAlias struct {
		A extraLeaf `cmd:"a" alias:"z"`
		B extraLeaf `cmd:"b" alias:"z"`
	}
	for name, cfg := range map[string]any{
		"alias on flag":   &badTag{},
		"empty alias":     &emptyAlias{},
		"name collision":  &collide{},
		"alias collision": &dupAlias{},
		"unknown target":  &extraDyn{},
		"empty name":      &extraDyn{spec: []SubcommandSpec{{Cmd: &extraLeaf{}}}},
		"nil cmd":         &extraDyn{spec: []SubcommandSpec{{Name: "n"}}},
		"non-pointer":     &extraDyn{spec: []SubcommandSpec{{Name: "n", Cmd: extraValCmd{}}}},
		"dyn collides":    &extraDyn{spec: []SubcommandSpec{{Name: "static", Cmd: &extraLeaf{}}}},
		"bad dyn struct":  &extraDyn{spec: []SubcommandSpec{{Name: "n", Cmd: &extraBadCmd{}}}},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "unknown target" {
				// CommandAliases of extraDyn names "dyn", which is absent.
				assert.ErrorIs(t, Validate(cfg), ErrInvalidSpecification)
				return
			}
			assert.ErrorIs(t, Validate(cfg), ErrInvalidSpecification)
		})
	}
}

type extraValCmd struct{}

func (extraValCmd) Run(context.Context) error { return nil }

type extraBadCmd struct {
	X int `flag:"x" default:"nope"`
}

func (*extraBadCmd) Run(context.Context) error { return nil }

type extraRest struct {
	Rest []string `narg:"rest"`
}

func (*extraRest) Run(context.Context) error { return nil }
func (*extraRest) Subcommands() []SubcommandSpec {
	return []SubcommandSpec{{Name: "n", Cmd: &extraLeaf{}}}
}

func Test_Subcommander_rest_conflict(t *testing.T) {
	t.Parallel()
	assert.ErrorIs(t, Validate(&extraRest{}), ErrInvalidSpecification)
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
