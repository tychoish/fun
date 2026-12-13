package confl

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/tychoish/fun/erc"
	"github.com/tychoish/fun/ers"
	"github.com/tychoish/fun/strut"
)

// Commander is the interface for subcommand structs used with ParseCommand.
// Flags are populated before Run is called; the caller is responsible for
// invoking Run on the returned Commander.
type Commander interface {
	Run(context.Context) error
}

var commanderType = reflect.TypeFor[Commander]()

type subcommandEntry struct {
	name string
	val  reflect.Value
	fs   *flag.FlagSet
	help string

	aliases []string
}

// AliasResolver is implemented by command structs that give their subcommands
// alternative names. CommandAliases maps each alias to the name of the
// subcommand it stands for.
type AliasResolver interface {
	CommandAliases() map[string]string
}

// SubcommandSpec describes a subcommand built at run time. Cmd must be a
// non-nil pointer to a struct; its flag: fields are bound like those of a
// cmd: field, and the parsed values are written through Cmd.
type SubcommandSpec struct {
	Name    string
	Help    string
	Aliases []string
	Cmd     Commander
}

// Subcommander is implemented by command structs that supply subcommands at
// run time. They are combined with the struct's cmd: fields. Subcommands may be
// called several times while parsing, validating, and printing usage, so it
// should be cheap and return equivalent specs each time; the Cmd of the spec
// selected by the parse is the one that receives the flags.
type Subcommander interface {
	Subcommands() []SubcommandSpec
}

// maxCommandDepth bounds the nesting of subcommands, which a self-referential
// Subcommander would otherwise make endless.
const maxCommandDepth = 32

// subcommandDef is a subcommand before its flags are bound.
type subcommandDef struct {
	name    string
	help    string
	aliases []string
	val     reflect.Value
	dynamic bool
}

func hasSubcommands(t reflect.Type) bool {
	if reflect.PointerTo(t).Implements(reflect.TypeFor[Subcommander]()) {
		return true
	}
	for f := range t.Fields() {
		if f.Tag.Get("cmd") != "" {
			return true
		}
	}
	return false
}

// subcommandDefs lists the subcommands of val: its cmd: fields, then those of
// its Subcommander. Aliases from alias: tags, AliasResolver and the specs are
// merged. It binds nothing and reports every specification error.
func subcommandDefs(val reflect.Value) ([]subcommandDef, error) {
	defs, err := fieldDefs(val)
	if err != nil {
		return nil, err
	}
	if val.CanAddr() {
		if defs, err = appendSpecDefs(defs, val.Addr()); err != nil {
			return nil, err
		}
		if defs, err = applyAliasResolver(defs, val.Addr()); err != nil {
			return nil, err
		}
	}
	if err := checkNarg(val.Type(), defs); err != nil {
		return nil, err
	}
	return defs, checkNames(defs)
}

// fieldDefs returns the subcommands declared by the cmd: fields of val.
func fieldDefs(val reflect.Value) ([]subcommandDef, error) {
	t := val.Type()
	var defs []subcommandDef
	for i := range t.NumField() {
		field := t.Field(i)
		aliasTag, hasAlias := field.Tag.Lookup("alias")
		name := field.Tag.Get("cmd")
		if name == "" {
			if hasAlias {
				return nil, ers.Wrapf(ErrInvalidSpecification,
					"field %q has alias: tag but no cmd: tag", field.Name)
			}
			continue
		}
		if _, hasFlag := field.Tag.Lookup("flag"); hasFlag {
			return nil, ers.Wrapf(ErrInvalidSpecification,
				"field %q has both flag: and cmd: tags; they are mutually exclusive",
				field.Name)
		}
		if !field.IsExported() {
			return nil, ers.Wrapf(ErrInvalidSpecification,
				"field %q with cmd: tag must be exported", field.Name)
		}
		fval := val.Field(i)
		if fval.Kind() != reflect.Struct {
			return nil, ers.Wrapf(ErrInvalidSpecification,
				"field %q has cmd: tag but is not a struct (got %s)",
				field.Name, fval.Kind())
		}
		def := subcommandDef{name: name, help: field.Tag.Get("help"), val: fval}
		if hasAlias {
			for a := range splitTrimmed(aliasTag, ",") {
				if a == "" {
					return nil, ers.Wrapf(ErrInvalidSpecification,
						"field %q has an empty entry in its alias: tag %q", field.Name, aliasTag)
				}
				def.aliases = append(def.aliases, a)
			}
		}
		defs = append(defs, def)
	}
	return defs, nil
}

// appendSpecDefs adds the specs of ptr, when it is a Subcommander, to defs.
func appendSpecDefs(defs []subcommandDef, ptr reflect.Value) ([]subcommandDef, error) {
	sc, ok := reflect.TypeAssert[Subcommander](ptr)
	if !ok {
		return defs, nil
	}
	for _, spec := range sc.Subcommands() {
		if spec.Name == "" {
			return nil, ers.Wrap(ErrInvalidSpecification, "subcommand spec has an empty name")
		}
		if spec.Cmd == nil {
			return nil, ers.Wrapf(ErrInvalidSpecification, "subcommand spec %q has a nil Cmd", spec.Name)
		}
		cval, err := unwrapConf(spec.Cmd)
		if err != nil {
			return nil, ers.Wrapf(err, "subcommand spec %q", spec.Name)
		}
		def := subcommandDef{name: spec.Name, help: spec.Help, val: cval, dynamic: true}
		for _, a := range spec.Aliases {
			if a = strings.TrimSpace(a); a != "" {
				def.aliases = append(def.aliases, a)
			}
		}
		defs = append(defs, def)
	}
	return defs, nil
}

// applyAliasResolver adds the aliases of ptr, when it is an AliasResolver, to
// the subcommands of defs they name.
func applyAliasResolver(defs []subcommandDef, ptr reflect.Value) ([]subcommandDef, error) {
	al, ok := reflect.TypeAssert[AliasResolver](ptr)
	if !ok {
		return defs, nil
	}
	aliases := al.CommandAliases()
	for _, alias := range slices.Sorted(maps.Keys(aliases)) {
		target := aliases[alias]
		i := slices.IndexFunc(defs, func(d subcommandDef) bool { return d.name == target })
		if i < 0 {
			return nil, ers.Wrapf(ErrInvalidSpecification,
				"alias %q refers to unknown subcommand %q", alias, target)
		}
		defs[i].aliases = append(defs[i].aliases, alias)
	}
	return defs, nil
}

// checkNarg rejects a narg:"rest" field in a struct of type t that has
// subcommands, since the rest of the arguments would name one.
func checkNarg(t reflect.Type, defs []subcommandDef) error {
	if len(defs) == 0 {
		return nil
	}
	for f := range t.Fields() {
		if f.Tag.Get("narg") == "rest" {
			return ers.Wrapf(ErrInvalidSpecification,
				"field %q has narg:\"rest\" but struct also has cmd: fields; they are incompatible",
				f.Name)
		}
	}
	return nil
}

// checkNames rejects a name or alias that two subcommands of defs share.
func checkNames(defs []subcommandDef) error {
	seen := map[string]string{}
	for _, d := range defs {
		for _, n := range append([]string{d.name}, d.aliases...) {
			if prev, dup := seen[n]; dup {
				return ers.Wrapf(ErrInvalidSpecification,
					"subcommand name or alias %q of %q is already used by %q", n, d.name, prev)
			}
			seen[n] = d.name
		}
	}
	return nil
}

// findSubcommand returns the entry named name, or having it as an alias.
func findSubcommand(entries []subcommandEntry, name string) int {
	return slices.IndexFunc(entries, func(e subcommandEntry) bool {
		return e.name == name || slices.Contains(e.aliases, name)
	})
}

// newSubFlagSet returns the FlagSet of the subcommand name of parent, which
// writes where parent does.
func newSubFlagSet(parent *flag.FlagSet, name string) *flag.FlagSet {
	fs := flag.NewFlagSet(strut.JOIN.WithConcat().Strings(parent.Name(), " ", name), flag.ContinueOnError)
	fs.SetOutput(parent.Output())
	return fs
}

// collectSubcommands scans the top-level struct val for fields tagged cmd: and
// returns one entry per field with a dedicated FlagSet already bound to the
// field's flags. The name of parent is the FlagSet name prefix. When there are
// any, a help subcommand is added unless the struct declares its own.
func collectSubcommands(val reflect.Value, parent *flag.FlagSet) ([]subcommandEntry, error) {
	defs, err := subcommandDefs(val)
	if err != nil {
		return nil, err
	}
	var entries []subcommandEntry
	for _, d := range defs {
		subcmdFS := newSubFlagSet(parent, d.name)
		if err := bindFlags(subcmdFS, d.val, "", 1); err != nil {
			return nil, err
		}
		if hasSubcommands(d.val.Type()) {
			installNestedUsage(subcmdFS, d.val)
		}
		entries = append(entries, subcommandEntry{
			name:    d.name,
			val:     d.val,
			fs:      subcmdFS,
			help:    d.help,
			aliases: d.aliases,
		})
	}
	if len(entries) == 0 || findSubcommand(entries, helpCommand) >= 0 {
		return entries, nil
	}
	help := &helpCmd{parent: parent}
	help.entries = append(entries, subcommandEntry{
		name: helpCommand,
		val:  reflect.ValueOf(help).Elem(),
		fs:   newSubFlagSet(parent, helpCommand),
		help: "print usage, of every subcommand or of the ones named",
	})
	return help.entries, nil
}

// installNestedUsage makes the usage of fs list the subcommands of val. They
// are collected when the usage is printed, so nothing recurses ahead of it.
func installNestedUsage(fs *flag.FlagSet, val reflect.Value) {
	fs.Usage = func() {
		inner, _ := collectSubcommands(val, fs) // a malformed child lists no subcommands
		printUsage(fs, inner)
	}
}

// validateCommanders checks that every subcommand entry implements Commander,
// recursing into nested subcommand structs. Used by ParseCommandArgs
// to enforce the Commander contract at all levels.
func validateCommanders(entries []subcommandEntry) error {
	return validateCommandersDepth(entries, 0)
}

func validateCommandersDepth(entries []subcommandEntry, depth int) error {
	if depth > maxCommandDepth {
		return ers.Wrapf(ErrInvalidSpecification, "subcommands nest deeper than %d levels", maxCommandDepth)
	}
	for _, e := range entries {
		addr := e.val.Addr()
		if !addr.Type().Implements(commanderType) && !e.val.Type().Implements(commanderType) {
			return ers.Wrapf(ErrInvalidSpecification,
				"subcommand %q type %s does not implement Commander",
				e.name, e.val.Type())
		}
		innerEntries, err := collectSubcommands(e.val, e.fs)
		if err != nil {
			return err
		}
		if err := validateCommandersDepth(innerEntries, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// selectSubcommand picks and parses the subcommand identified by remaining[0].
// Returns the pointer-to-subcommand-struct as any, or (nil, ers.ErrNotFound)
// when no subcommand name appears in remaining or no cmd: fields exist.
func selectSubcommand(entries []subcommandEntry, remaining []string, exitOnHelp bool) (any, error) {
	if len(entries) == 0 {
		return nil, ers.ErrNotFound
	}

	if len(remaining) == 0 {
		return nil, ers.ErrNotFound
	}

	subcmdName := remaining[0]
	subArgs := remaining[1:]

	mi := findSubcommand(entries, subcmdName)
	if mi < 0 {
		return nil, ers.Wrapf(ErrInvalidInput, "unknown subcommand %q", subcmdName)
	}
	matched := &entries[mi]

	untilFlags := collectUntilFlags(matched.val, "")
	if len(untilFlags) > 0 {
		subArgs = expandUntilArgs(subArgs, untilFlags)
	}

	if err := matched.fs.Parse(subArgs); err != nil {
		callWhen(errors.Is(err, flag.ErrHelp) && exitOnHelp, os.Exit, 0)
		return nil, err
	}

	if err := populateRestField(matched.val, matched.fs.Args()); err != nil {
		return nil, err
	}

	if err := checkRequired(matched.val, ""); err != nil {
		return nil, err
	}

	// Try to recurse into nested subcommands. If the matched struct has cmd:
	// fields and a further subcommand name appears in the remaining args, select
	// it. A ErrNotFound result means no nested subcommand was named; return the
	// current level instead.
	innerEntries, err := collectSubcommands(matched.val, matched.fs)
	if err != nil {
		return nil, err
	}
	if len(innerEntries) > 0 {
		inner, err := selectSubcommand(innerEntries, matched.fs.Args(), exitOnHelp)
		if err != nil && !errors.Is(err, ers.ErrNotFound) {
			return nil, err
		}
		if err == nil {
			return inner, nil
		}
	}

	return matched.val.Addr().Interface(), nil
}

// DispatchArgs parses args against fs and cfg: global flags, then subcommand
// selection. It returns the selected subcommand struct pointer as any, or
// ErrDispatchNoSelection when no subcommand was named. Subcommand types need
// not implement Commander.
//
// It reads neither os.Args nor flag.CommandLine, so independent parses can run
// concurrently. A help request returns flag.ErrHelp, unless fs was created with
// flag.ExitOnError, in which case the process exits with status 0.
func DispatchArgs(fs *flag.FlagSet, conf any, args []string) (any, error) {
	val, err := unwrapConf(conf)
	if err != nil {
		return nil, err
	}

	entries, err := collectSubcommands(val, fs)
	if err != nil {
		return nil, err
	}

	if err := parseAndCheck(fs, val, args); err != nil {
		return nil, err
	}

	result, err := selectSubcommand(entries, fs.Args(), fs.ErrorHandling() == flag.ExitOnError)
	if err != nil {
		if errors.Is(err, ers.ErrNotFound) {
			return nil, erc.Join(err, ErrDispatchNoSelection)
		}
		return nil, err
	}
	return result, nil
}

const helpCommand = "help"

// helpCmd is the help subcommand collectSubcommands adds. It prints the usage
// of parent and the subcommands entries, or of the subcommand Topics name.
type helpCmd struct {
	Topics  []string `narg:"rest"`
	parent  *flag.FlagSet
	entries []subcommandEntry
}

func (h *helpCmd) Run(context.Context) error { return writeHelp(h.parent, h.entries, h.Topics) }

// printUsage prints the flags of fs and then entries. Program names are base
// names, so the output is the same wherever the binary ran.
func printUsage(fs *flag.FlagSet, entries []subcommandEntry) {
	fmt.Fprintf(fs.Output(), "Usage of %s:\n", filepath.Base(fs.Name()))
	fs.PrintDefaults()
	printSubcommands(fs.Output(), entries)
}

func printSubcommands(w io.Writer, entries []subcommandEntry) {
	fmt.Fprintf(w, "\nSubcommands:\n")
	labels := make([]string, len(entries))
	width := 16
	for i, e := range entries {
		labels[i] = e.name
		if len(e.aliases) > 0 {
			labels[i] += " (" + strings.Join(e.aliases, ", ") + ")"
		}
		width = max(width, len(labels[i]))
	}
	for i, e := range entries {
		if e.help != "" {
			fmt.Fprintf(w, "  %-*s %s\n", width, labels[i], e.help)
		} else {
			fmt.Fprintf(w, "  %s\n", labels[i])
		}
	}
}

// writeHelp prints the flags of fs, its subcommands, and the flags of every
// subcommand under a "## name" heading. With names it prints the usage of the
// subcommand they name.
//
// Program names are base names, so the output is the same wherever the binary
// ran, as under go run. That is why the root usage is printed here and not by
// fs.Usage, whose default names the full path.
func writeHelp(fs *flag.FlagSet, entries []subcommandEntry, names []string) error {
	if len(names) == 0 {
		printUsage(fs, entries)
		return writeEntries(fs, entries, "")
	}
	i := findSubcommand(entries, names[0])
	if i < 0 {
		return ers.Wrapf(ErrInvalidInput, "unknown subcommand %q", names[0])
	}
	e := entries[i]
	e.fs.Init(filepath.Base(e.fs.Name()), e.fs.ErrorHandling())
	if len(names) == 1 {
		e.fs.Usage()
		return nil
	}
	inner, err := collectSubcommands(e.val, e.fs)
	if err != nil {
		return err
	}
	return writeHelp(e.fs, inner, names[1:])
}

// writeEntries prints the flags of each entry and of its nested subcommands,
// each under a heading of its full command name. The help subcommands have no
// flags to print.
func writeEntries(fs *flag.FlagSet, entries []subcommandEntry, prefix string) error {
	for _, e := range entries {
		if _, ok := reflect.TypeAssert[*helpCmd](e.val.Addr()); ok {
			continue
		}
		fmt.Fprintf(fs.Output(), "\n## %s\n", strut.JOIN.WithConcat().Strings(prefix, e.name))
		e.fs.PrintDefaults()
		inner, err := collectSubcommands(e.val, e.fs)
		if err != nil {
			return err
		}
		if err := writeEntries(fs, inner, strut.JOIN.WithConcat().Strings(prefix, e.name, " ")); err != nil {
			return err
		}
	}
	return nil
}

// ParseCommandArgs parses args against fs and cfg: global flags, then
// subcommand selection and flag parsing, returning the selected subcommand as a
// Commander. Every cmd: field must implement Commander. When no subcommand is
// named and cfg itself implements Commander it returns cfg; otherwise it
// returns ErrDispatchNoSelection. It installs a Usage function on fs that lists
// the subcommands.
//
// It reads neither os.Args nor flag.CommandLine, so independent parses can run
// concurrently. A help request returns flag.ErrHelp, unless fs was created with
// flag.ExitOnError, in which case the process exits with status 0.
func ParseCommandArgs(fs *flag.FlagSet, conf any, args []string) (Commander, error) {
	val, err := unwrapConf(conf)
	if err != nil {
		return nil, err
	}

	entries, err := collectSubcommands(val, fs)
	if err != nil {
		return nil, err
	}

	if err := validateCommanders(entries); err != nil {
		return nil, err
	}

	if len(entries) > 0 {
		if origUsage := fs.Usage; origUsage != nil {
			fs.Usage = func() {
				origUsage()
				printSubcommands(fs.Output(), entries)
			}
		} else {
			fs.Usage = func() { printUsage(fs, entries) }
		}
	}

	result, err := DispatchArgs(fs, conf, args)
	if err != nil {
		if errors.Is(err, ErrDispatchNoSelection) {
			// No subcommand named; return root Commander if conf implements it.
			if cmd, ok := conf.(Commander); ok {
				return cmd, nil
			}
		}
		return nil, err
	}

	return tryCastCommander(result)
}

func tryCastCommander[T any](result T) (Commander, error) {
	cmd, ok := any(result).(Commander)
	if !ok {
		return nil, ers.Wrapf(ErrInvalidSpecification,
			"selected subcommand type %T does not implement Commander", result)
	}
	return cmd, nil
}
