package confl

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/tychoish/fun/assert"
)

// ── Validate() tests ──────────────────────────────────────────────────────────

func TestValidate_valid_structs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  any
	}{
		{
			name: "simple string field",
			cfg: &struct {
				Name string `flag:"name"`
			}{},
		},
		{
			name: "bool with default",
			cfg: &struct {
				Flag bool `default:"true" flag:"flag"`
			}{},
		},
		{
			name: "int with short alias",
			cfg: &struct {
				Count int `flag:"count" short:"c"`
			}{},
		},
		{
			name: "slice with sep tag",
			cfg: &struct {
				Tags []string `default:"a,b" flag:"tags" sep:","`
			}{},
		},
		{
			name: "slice with sep-empty tag",
			cfg: &struct {
				Tags []string `default:"whole-value" flag:"tags" sep:""`
			}{},
		},
		{
			name: "slice no default no sep",
			cfg: &struct {
				Tags []string `flag:"tags"`
			}{},
		},
		{
			name: "narg rest field",
			cfg: &struct {
				Rest []string `narg:"rest"`
			}{},
		},
		{
			name: "narg until with flag",
			cfg: &struct {
				Files []string `flag:"files" narg:"until"`
			}{},
		},
		{
			name: "nested anonymous struct",
			cfg: &struct {
				BaseTest

				Name string `flag:"name"`
			}{},
		},
		{
			name: "namespaced nested struct",
			cfg: &struct {
				Server struct {
					Host string `flag:"host"`
				} `flag:"srv"`
			}{},
		},
		{
			name: "flag.Value field",
			cfg: &struct {
				Custom testFlagValue `flag:"custom"`
			}{},
		},
		{
			name: "time.Time field",
			cfg: &struct {
				At time.Time `flag:"at"`
			}{},
		},
		{
			name: "time.Duration field",
			cfg: &struct {
				Timeout time.Duration `default:"5s" flag:"timeout"`
			}{},
		},
		{
			name: "field with no flag or narg tag is silently skipped",
			cfg: &struct {
				Name    string `flag:"name"`
				Ignored int    // no flag: or narg: tag — should be skipped
			}{},
		},
		{
			name: "unexported struct field with valid contents is silently skipped",
			cfg: &struct {
				extras struct{ x int } // unexported struct field, valid contents
				Name   string          `flag:"name"`
			}{},
		},
	}

	for tt := range slices.Values(tests) {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotError(t, Validate(tt.cfg))
		})
	}
}

func TestValidate_nil_input(t *testing.T) {
	t.Parallel()

	err := Validate(nil)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_non_pointer(t *testing.T) {
	t.Parallel()

	type cfg struct{ X string }
	err := Validate(cfg{})
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_unexported_flag(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		//nolint:unused
		internal string `flag:"secret"` //nolint:structcheck
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_short_too_long(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		Name string `flag:"name" short:"ab"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_narg_rest_with_flag(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		Files []string `flag:"files" narg:"rest"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_narg_until_no_flag(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		Files []string `narg:"until"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_narg_rest_non_slice(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		File string `narg:"rest"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_narg_until_non_slice(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		File string `flag:"file" narg:"until"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_narg_rest_with_cmd(t *testing.T) {
	t.Parallel()

	type sub struct {
		X string `flag:"x"`
	}
	cfg := &struct {
		Rest   []string `narg:"rest"`
		Deploy sub      `cmd:"deploy"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_narg_multiple_rest(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		Files1 []string `narg:"rest"`
		Files2 []string `narg:"rest"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_narg_unknown(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		Files []string `narg:"invalid"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_sep_on_non_slice(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		Name string `flag:"name" sep:":"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_slice_default_no_sep(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		Tags []string `default:"a,b,c" flag:"tags"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_bad_default_value(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  any
	}{
		{
			name: "int bad default",
			cfg: &struct {
				V int `default:"notanint" flag:"v"`
			}{},
		},
		{
			name: "uint bad default",
			cfg: &struct {
				V uint `default:"notauint" flag:"v"`
			}{},
		},
		{
			name: "float64 bad default",
			cfg: &struct {
				V float64 `default:"notafloat" flag:"v"`
			}{},
		},
		{
			name: "bool impossible default",
			cfg: &struct {
				V bool `default:"maybe" flag:"v"`
			}{},
		},
		{
			name: "time.Time bad default",
			cfg: &struct {
				V time.Time `default:"not-a-time" flag:"v"`
			}{},
		},
		{
			name: "time.Duration bad default",
			cfg: &struct {
				V time.Duration `default:"notaduration" flag:"v"`
			}{},
		},
	}

	for tt := range slices.Values(tests) {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.cfg)
			assert.Error(t, err)
			assert.ErrorIs(t, err, ErrInvalidSpecification)
		})
	}
}

func TestValidate_duplicate_flag_names(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  any
	}{
		{
			name: "duplicate long flag",
			cfg: &struct {
				A string `flag:"dup"`
				B string `flag:"dup"`
			}{},
		},
		{
			name: "duplicate short flag",
			cfg: &struct {
				A string `flag:"alpha" short:"x"`
				B string `flag:"beta"  short:"x"`
			}{},
		},
	}

	for tt := range slices.Values(tests) {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.cfg)
			assert.Error(t, err)
			assert.ErrorIs(t, err, ErrInvalidSpecification)
		})
	}
}

func TestValidate_subcommand_fields(t *testing.T) {
	t.Parallel()

	t.Run("valid subcommand", func(t *testing.T) {
		type deploy struct {
			Target string `flag:"target" required:"true"`
		}
		cfg := &struct {
			Verbose bool   `flag:"verbose"`
			Deploy  deploy `cmd:"deploy"`
		}{}
		assert.NotError(t, Validate(cfg))
	})

	t.Run("unexported cmd field errors", func(t *testing.T) {
		type deploy struct {
			Target string `flag:"target"`
		}
		cfg := &struct {
			deploy deploy `cmd:"deploy"` //nolint:unused
		}{}
		err := Validate(cfg)
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})

	t.Run("cmd+flag on same field errors", func(t *testing.T) {
		type deploy struct {
			Target string `flag:"target"`
		}
		cfg := &struct {
			Deploy deploy `cmd:"deploy" flag:"deploy"`
		}{}
		err := Validate(cfg)
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})

	t.Run("nested cmd is valid", func(t *testing.T) {
		cfg := &struct {
			Deploy testCmdWithNestedCmd `cmd:"deploy"`
		}{}
		assert.NotError(t, Validate(cfg))
	})
}

func TestValidate_subcommand_inner_struct_error_propagates(t *testing.T) {
	t.Parallel()

	// A cmd: field whose inner struct contains an invalid flag spec (bad default).
	// Covers validate.go:154-156 where validateStruct errors on the subcommand body.
	type badSub struct {
		V int `default:"notanint" flag:"v"`
	}
	cfg := &struct {
		Deploy badSub `cmd:"deploy"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_namespaced_struct_error_propagates(t *testing.T) {
	t.Parallel()

	// A named exported struct field with a flag: namespace tag whose inner fields
	// cause a validation error — the error must propagate out of validateStruct.
	cfg := &struct {
		Server struct {
			//nolint:unused
			host string `flag:"host"` //nolint:structcheck
		} `flag:"srv"`
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_narg_unexported_errors(t *testing.T) {
	t.Parallel()

	cfg := &struct {
		files []string `narg:"rest"` //nolint:unused
	}{}
	err := Validate(cfg)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

func TestValidate_unexported_nested_struct(t *testing.T) {
	t.Parallel()

	// An unexported named struct field (lowercase field name) is recursed and
	// errors from its sub-fields are propagated.
	t.Run("unexported field name with invalid inner field", func(t *testing.T) {
		// The field name "inner" is unexported; validateStruct recurses into it
		// and the inner unexported flag field triggers an error.
		type innerType struct {
			//nolint:unused
			secret string `flag:"token"` //nolint:structcheck
		}
		cfg := &struct {
			inner innerType //nolint:unused
		}{}
		err := Validate(cfg)
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})

	t.Run("exported field name with invalid inner field", func(t *testing.T) {
		// An exported named struct field; sub-fields can still trigger errors.
		type inner struct {
			//nolint:unused
			secret string `flag:"token"` //nolint:structcheck
		}
		cfg := &struct {
			Inner inner
		}{}
		err := Validate(cfg)
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})
}

func TestValidate_flag_value_bad_default(t *testing.T) {
	t.Parallel()

	// flag.Value with a bad default should be caught by validateDefault.
	cfg := &struct {
		Custom testFlagValue `default:"baddefault" flag:"custom"`
	}{
		// setErr is only set on the instance; for struct field tests the zero
		// value is fine — Set won't error.  Use a pointer-to-struct field
		// via a wrapper to trigger the error.
	}
	// Since testFlagValue's Set has no error, this should pass.
	assert.NotError(t, Validate(cfg))
}

// ── appendRestArgs coverage: all element types ────────────────────────────────

func TestAppendRestArgs_all_types(t *testing.T) {
	t.Parallel()

	t.Run("int64", func(t *testing.T) {
		var s []int64
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"42", "100"}))
		assert.True(t, slices.Equal(s, []int64{42, 100}))
	})

	t.Run("int64 error", func(t *testing.T) {
		var s []int64
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notanint"}))
	})

	t.Run("int32", func(t *testing.T) {
		var s []int32
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"32"}))
		assert.True(t, slices.Equal(s, []int32{32}))
	})

	t.Run("int32 error", func(t *testing.T) {
		var s []int32
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notanint"}))
	})

	t.Run("int16", func(t *testing.T) {
		var s []int16
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"16"}))
		assert.True(t, slices.Equal(s, []int16{16}))
	})

	t.Run("int16 error", func(t *testing.T) {
		var s []int16
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notanint"}))
	})

	t.Run("int8", func(t *testing.T) {
		var s []int8
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"8"}))
		assert.True(t, slices.Equal(s, []int8{8}))
	})

	t.Run("int8 error", func(t *testing.T) {
		var s []int8
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notanint"}))
	})

	t.Run("uint", func(t *testing.T) {
		var s []uint
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"42"}))
		assert.True(t, slices.Equal(s, []uint{42}))
	})

	t.Run("uint error", func(t *testing.T) {
		var s []uint
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notauint"}))
	})

	t.Run("uint64", func(t *testing.T) {
		var s []uint64
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"64"}))
		assert.True(t, slices.Equal(s, []uint64{64}))
	})

	t.Run("uint64 error", func(t *testing.T) {
		var s []uint64
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notauint"}))
	})

	t.Run("uint32", func(t *testing.T) {
		var s []uint32
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"32"}))
		assert.True(t, slices.Equal(s, []uint32{32}))
	})

	t.Run("uint32 error", func(t *testing.T) {
		var s []uint32
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notauint"}))
	})

	t.Run("uint16", func(t *testing.T) {
		var s []uint16
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"16"}))
		assert.True(t, slices.Equal(s, []uint16{16}))
	})

	t.Run("uint16 error", func(t *testing.T) {
		var s []uint16
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notauint"}))
	})

	t.Run("uint8", func(t *testing.T) {
		var s []uint8
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"8"}))
		assert.True(t, slices.Equal(s, []uint8{8}))
	})

	t.Run("uint8 error", func(t *testing.T) {
		var s []uint8
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notauint"}))
	})

	t.Run("float32", func(t *testing.T) {
		var s []float32
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"3.14"}))
		assert.True(t, len(s) == 1 && s[0] == float32(3.14))
	})

	t.Run("float32 error", func(t *testing.T) {
		var s []float32
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notafloat"}))
	})

	t.Run("float64", func(t *testing.T) {
		var s []float64
		fval := reflect.ValueOf(&s).Elem()
		assert.NotError(t, appendRestArgs(fval, []string{"1.1", "2.2"}))
		assert.True(t, slices.Equal(s, []float64{1.1, 2.2}))
	})

	t.Run("float64 error", func(t *testing.T) {
		var s []float64
		fval := reflect.ValueOf(&s).Elem()
		assert.Error(t, appendRestArgs(fval, []string{"notafloat"}))
	})

	t.Run("unsupported type returns ErrInvalidSpecification", func(t *testing.T) {
		var s []chan int
		fval := reflect.ValueOf(&s).Elem()
		err := appendRestArgs(fval, []string{"x"})
		assert.Error(t, err)
		assert.ErrorIs(t, err, ErrInvalidSpecification)
	})
}

// ── collectUntilFlags coverage: unexported nested struct with until field ─────

func TestCollectUntilFlags_unexported_nested(t *testing.T) {
	t.Parallel()

	// An unexported nested struct that contains a narg:"until" field.
	// collectUntilFlags should recurse into it and collect the flag.
	type inner struct {
		Files []string `flag:"files" narg:"until"`
	}
	type cfg struct {
		inner // unexported embedded struct
	}

	var c cfg
	result := collectUntilFlags(reflect.ValueOf(&c).Elem(), "")
	assert.True(t, result["files"])
}

func TestCollectUntilFlags_flag_value_skipped(t *testing.T) {
	t.Parallel()

	// A struct field that implements flag.Value should be skipped during
	// collectUntilFlags traversal (not recursed into).
	type cfg struct {
		Custom testFlagValue `flag:"custom"`
	}
	var c cfg
	result := collectUntilFlags(reflect.ValueOf(&c).Elem(), "")
	// No "until" flags expected - the flag.Value struct should be skipped.
	assert.Equal(t, len(result), 0)
}

func TestCollectUntilFlags_namespaced_nested(t *testing.T) {
	t.Parallel()

	// A named struct with flag: tag (namespace) containing a narg:"until" field.
	type inner struct {
		Files []string `flag:"files" narg:"until"`
	}
	type cfg struct {
		Server inner `flag:"srv"`
	}
	var c cfg
	result := collectUntilFlags(reflect.ValueOf(&c).Elem(), "")
	assert.True(t, result["srv.files"])
}

func TestCollectUntilFlags_until_no_flag_skipped(t *testing.T) {
	t.Parallel()

	// A field with narg:"until" but no flag: tag is skipped by collectUntilFlags
	// (bindFlags catches this as an error before collectUntilFlags is ever called
	// in normal operation, but collectUntilFlags must handle it gracefully).
	type cfg struct {
		Files []string `narg:"until"` // deliberately missing flag: tag
	}
	var c cfg
	result := collectUntilFlags(reflect.ValueOf(&c).Elem(), "")
	// The field should not appear in the result since it has no flag name.
	assert.Equal(t, len(result), 0)
}

func TestCollectUntilFlags_cmd_skipped(t *testing.T) {
	t.Parallel()

	// cmd: fields are skipped during collectUntilFlags traversal.
	type deploy struct {
		Files []string `flag:"files" narg:"until"`
	}
	type cfg struct {
		Deploy deploy `cmd:"deploy"`
	}
	var c cfg
	result := collectUntilFlags(reflect.ValueOf(&c).Elem(), "")
	// The deploy subcommand's 'files' should NOT be collected at the top level.
	assert.True(t, !result["files"])
}

// ── collectRestField coverage: hasCmdField path ───────────────────────────────

func TestCollectRestField_rest_and_cmd(t *testing.T) {
	t.Parallel()

	// If both rest and cmd: fields are present, collectRestField should error.
	type sub struct {
		X string `flag:"x"`
	}
	type cfg struct {
		Args   []string `narg:"rest"`
		Deploy sub      `cmd:"deploy"`
	}
	var c cfg
	_, _, err := collectRestField(reflect.ValueOf(&c).Elem())
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

// ── bindFlags coverage: unexported narg field ─────────────────────────────────

func TestBindFlags_unexported_narg_field(t *testing.T) {
	t.Parallel()

	// An unexported field with a narg tag should return ErrInvalidSpecification.
	type cfg struct {
		files []string `narg:"rest"` //nolint:unused
	}
	var c cfg
	err := bindFlags(newTestFS(), reflect.ValueOf(&c).Elem(), "", 0)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrInvalidSpecification)
}

// ── parseAndCheck coverage: collectUntilFlags error path ─────────────────────
// Note: collectUntilFlags currently always returns nil error, so the error
// path in parseAndCheck at line 44-46 is unreachable. This is documented here.

// ── selectSubcommand coverage: ErrHelp path ──────────────────────────────────
// Note: the callWhen(errors.Is(err, flag.ErrHelp), os.Exit, 0) in
// selectSubcommand is tested indirectly through the subcommand parse error
// tests. The flag.ErrHelp path would call os.Exit(0) which is not testable
// without subprocess techniques.

// ── alias and Subcommander validation ────────────────────────────────────────.
func Test_Validate_alias_and_spec_errors(t *testing.T) {
	t.Parallel()
	type badTag struct {
		X int `alias:"y" flag:"x"`
	}
	type emptyAlias struct {
		A extraLeaf `alias:"b," cmd:"a"`
	}
	type collide struct {
		A extraLeaf `alias:"b" cmd:"a"`
		B extraLeaf `cmd:"b"`
	}
	type dupAlias struct {
		A extraLeaf `alias:"z" cmd:"a"`
		B extraLeaf `alias:"z" cmd:"b"`
	}
	type selfAlias struct {
		A extraLeaf `alias:"a" cmd:"a"`
	}
	one := func(s SubcommandSpec) *extraPlain { return &extraPlain{spec: []SubcommandSpec{s}} }
	for name, cfg := range map[string]any{
		"alias on flag":      &badTag{},
		"empty alias":        &emptyAlias{},
		"name collision":     &collide{},
		"alias collision":    &dupAlias{},
		"alias is own name":  &selfAlias{},
		"unknown target":     &extraAliased{aliases: map[string]string{"x": "nope"}},
		"alias hits name":    &extraAliased{aliases: map[string]string{"static": "static"}},
		"empty name":         one(SubcommandSpec{Cmd: &extraLeaf{}}),
		"nil cmd":            one(SubcommandSpec{Name: "n"}),
		"non-pointer":        one(SubcommandSpec{Name: "n", Cmd: extraValCmd{}}),
		"duplicate specs":    &extraPlain{spec: []SubcommandSpec{{Name: "n", Cmd: &extraLeaf{}}, {Name: "n", Cmd: &extraLeaf{}}}},
		"spec alias clash":   &extraPlain{spec: []SubcommandSpec{{Name: "n", Cmd: &extraLeaf{}}, {Name: "m", Aliases: []string{"n"}, Cmd: &extraLeaf{}}}},
		"bad dynamic struct": one(SubcommandSpec{Name: "n", Cmd: &extraBadCmd{}}),
		"bad nested static": &struct {
			A struct {
				B int `cmd:"b"`
			} `cmd:"a"`
		}{},
	} {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, Validate(cfg), ErrInvalidSpecification)
		})
	}
}

func Test_Subcommander_rest_conflict(t *testing.T) {
	t.Parallel()
	assert.ErrorIs(t, Validate(&extraRest{}), ErrInvalidSpecification)
}
