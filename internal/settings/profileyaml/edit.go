package profileyaml

import (
	"maps"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/yamledit"
	"go.yaml.in/yaml/v3"
)

// Op is one edit to a profiles.yaml. An edit naming a missing profile is
// refused so an action on a stale row cannot silently do nothing (I8).
//
//sumtype:decl
type Op interface{ profileEdit() }

// KindEdit changes a profile's agent kind.
type KindEdit struct{ Name, Kind string }

func (KindEdit) profileEdit() {}

// ArgsEdit replaces a profile's arguments in order.
type ArgsEdit struct {
	Name string
	Args []string
}

func (ArgsEdit) profileEdit() {}

// EnvEdit replaces the environment in the order supplied.
type EnvEdit struct {
	Name  string
	Pairs []settings.EnvPair
}

func (EnvEdit) profileEdit() {}

// AddEdit appends a profile.
type AddEdit struct{ Name, Kind string }

func (AddEdit) profileEdit() {}

// RemoveEdit removes a profile.
type RemoveEdit struct{ Name string }

func (RemoveEdit) profileEdit() {}

// RenameEdit changes a profile's key while preserving its place and contents.
type RenameEdit struct{ Name, NewName string }

func (RenameEdit) profileEdit() {}

type modelSettingEdit struct {
	name, key string
	value     *yaml.Node
}

func (modelSettingEdit) profileEdit() {}

// SetModel writes or clears the model.
func SetModel(name string, value agentmodel.Model) Op {
	return setModelSetting(name, "model", agentmodel.Settings{Model: value})
}

// SetEffort writes or clears the reasoning effort.
func SetEffort(name string, value agentmodel.Effort) Op {
	return setModelSetting(name, "effort", agentmodel.Settings{Effort: value})
}

// SetFast writes or clears the fast mode override.
func SetFast(name string, value agentmodel.Fast) Op {
	return setModelSetting(name, "fast", agentmodel.Settings{Fast: value})
}

func setModelSetting(name, key string, settings agentmodel.Settings) Op {
	return modelSettingEdit{name: name, key: key, value: modelSettingNode(key, settings)}
}

// EditYAML changes one place in a profiles.yaml and writes the file back
// (spec/41 S1).
//
// It reads the yaml.Node tree to find the profile the op names, and the tree edit
// also says what value has to come out; the file itself is written by replacing
// the lines that value lives on, so every line the op does not touch comes back
// byte for byte — the comments, the blank lines, the order of the profiles, the
// indent a person wrote, a flow value on the key's line and even the line ending
// (CRLF) stay as they were. A new profile goes after the last one, the way a
// person appends one; args and env keep the form the file wrote them in.
//
// The written text is read back and compared with the tree the op means, so a
// line the edit placed on the wrong line is caught here rather than written. The
// shapes a line edit cannot rewrite (a `<<:` merge, an anchored value or a `*`
// alias) are refused with error.edit_shape instead of being rewritten whole; that
// sentence names the file as path writes it, so a screen hands in the path it
// shows (spec/42 R2).
//
// It does not check the profiles: whether a template that reads one still reads
// is another gate's to stop (C2), and a screen checks before it writes rather
// than after.
func EditYAML(text []byte, path string, op Op) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(text, &doc); err != nil {
		return nil, i18n.Errorf("error.edit_yaml", path, err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, i18n.Errorf("error.edit_not_mapping", path)
	}
	root := doc.Content[0]
	if key, ok := yamledit.ShapeKeyOf(root); ok {
		return nil, i18n.Errorf("error.edit_shape", path, key)
	}

	profiles := yamledit.MappingValue(root, "profiles")
	switch op := op.(type) {
	case AddEdit:
		return writeEdit(text, path, func(src *yamledit.Source) error {
			return addLines(src, root, profiles, op)
		}, func(want *yaml.Node) error {
			if _, ok := findProfile(want, op.Name); ok {
				return i18n.Errorf("error.edit_profile_twice", op.Name)
			}
			want.Content = append(want.Content, scalarValue(op.Name),
				&yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
					scalarValue("kind"), scalarValue(op.Kind),
				}})
			return nil
		})
	case RemoveEdit:
		return writeEdit(text, path, func(src *yamledit.Source) error {
			if yamledit.MappingKeyNode(profiles, op.Name) == nil {
				return i18n.Errorf("error.edit_no_profile", op.Name)
			}
			removeProfileLines(src, root, profiles, op.Name)
			return nil
		}, func(want *yaml.Node) error {
			removeMapKey(want, op.Name)
			return nil
		})
	case RenameEdit:
		return writeEdit(text, path, func(src *yamledit.Source) error {
			return renameLines(src, profiles, op)
		}, func(want *yaml.Node) error {
			return renameTree(want, op)
		})
	case KindEdit:
		return writeField(text, path, profiles, op.Name, "kind", scalarValue(op.Kind), func(src *yamledit.Source, item *yaml.Node) error {
			return putKeyLines(src, item, "kind", op.Kind, "profiles."+op.Name+".kind")
		})
	case ArgsEdit:
		return writeField(text, path, profiles, op.Name, "args", seqValue(op.Args), func(src *yamledit.Source, item *yaml.Node) error {
			if len(op.Args) == 0 && item.Style&yaml.FlowStyle != 0 {
				yamledit.RemoveFlowKeyLines(src, item, "args")
				return nil
			}
			return yamledit.ReplaceSeq(src, item, "args", op.Args)
		})
	case EnvEdit:
		env := make(map[string]string, len(op.Pairs))
		for _, pair := range op.Pairs {
			env[pair.Key] = pair.Value
		}
		return writeField(text, path, profiles, op.Name, "env", mapValue(env), func(src *yamledit.Source, item *yaml.Node) error {
			if len(op.Pairs) == 0 && item.Style&yaml.FlowStyle != 0 {
				yamledit.RemoveFlowKeyLines(src, item, "env")
				return nil
			}
			return yamledit.ReplaceMap(src, item, "env", orderedEnvPairs(op.Pairs))
		})
	case modelSettingEdit:
		return writeField(text, path, profiles, op.name, op.key, op.value, func(src *yamledit.Source, item *yaml.Node) error {
			return putModelSettingLines(src, item, op.key, op.value, "profiles."+op.name+"."+op.key)
		})
	default:
		return nil, i18n.Errorf("error.edit_unknown_op")
	}
}

// writeField finds the existing profile independently in the source and
// expected tree. A nil value removes the corresponding key from the tree.
func writeField(text []byte, path string, profiles *yaml.Node, name, key string, value *yaml.Node, lines func(*yamledit.Source, *yaml.Node) error) ([]byte, error) {
	item, ok := findProfile(profiles, name)
	if !ok {
		return nil, i18n.Errorf("error.edit_no_profile", name)
	}
	return writeEdit(text, path, func(src *yamledit.Source) error {
		return lines(src, item)
	}, func(want *yaml.Node) error {
		item, ok := findProfile(want, name)
		if !ok {
			return i18n.Errorf("error.edit_no_profile", name)
		}
		putValue(item, key, value)
		return nil
	})
}

func writeEdit(text []byte, path string, lines func(*yamledit.Source) error, tree func(*yaml.Node) error) ([]byte, error) {
	src := yamledit.New(text, path)
	if err := lines(src); err != nil {
		return nil, err
	}
	var want yaml.Node
	if err := yaml.Unmarshal(text, &want); err != nil {
		return nil, i18n.Errorf("error.edit_yaml", path, err)
	}
	if err := tree(ensureMapping(want.Content[0], "profiles")); err != nil {
		return nil, err
	}
	out := src.Bytes()
	if err := yamledit.SameValues(&want, out, path, profileSaveBug()); err != nil {
		return nil, err
	}
	return out, nil
}

// profileSaveBug is what a save of profiles.yaml says when hergy's own write
// does not read back: the screen that stopped, and the YAML tab that edits the
// same file by hand (d-040e E3).
func profileSaveBug() yamledit.Bug {
	return yamledit.Bug{
		Operation:  i18n.T("bug.operation_profile_save"),
		Workaround: i18n.T("bug.workaround_profiles_yaml"),
	}
}

// removeProfileLines takes one profile out of the profiles: mapping. A file that
// wrote the mapping as a flow collection ({a: …, b: …}) loses the entry's own
// text; a file whose mapping held no other entry says the mapping is empty on
// the key's own line (`profiles: {}`), since a bare `profiles:` reads as a null
// value and not as the empty mapping the op means (ac-adb6). Every other line
// stays as it was.
func removeProfileLines(src *yamledit.Source, root, profiles *yaml.Node, name string) {
	if profiles.Style&yaml.FlowStyle != 0 {
		yamledit.RemoveFlowKeyLines(src, profiles, name)
		return
	}
	yamledit.RemoveKeyLines(src, profiles, name)
	if len(profiles.Content) == 2 {
		emptyMappingLine(src, root, "profiles")
	}
}

// emptyMappingLine writes `{}` on a key's own line, keeping the indent and any
// comment the file had after the key, so the key reads as the empty mapping it
// now holds.
func emptyMappingLine(src *yamledit.Source, root *yaml.Node, key string) {
	keyNode := yamledit.MappingKeyNode(root, key)
	if keyNode == nil {
		return
	}
	line := src.Line(keyNode.Line)
	start := yamledit.ByteColumn(line, keyNode.Column)
	colon := start + strings.IndexByte(line[start:], ':')
	if colon < start {
		return
	}
	rest := strings.TrimRight(line[colon+1:], " \t")
	src.ReplaceLine(keyNode.Line, []string{line[:colon+1] + " {}" + rest})
}

// renameLines writes another name on one profile's key, on the key's own line,
// so the profile stays where it was and the comments above it stay with it.
func renameLines(src *yamledit.Source, profiles *yaml.Node, op RenameEdit) error {
	if profiles == nil || yamledit.MappingKeyNode(profiles, op.Name) == nil {
		return i18n.Errorf("error.edit_no_profile", op.Name)
	}
	if op.NewName == op.Name {
		return nil
	}
	if yamledit.MappingKeyNode(profiles, op.NewName) != nil {
		return i18n.Errorf("error.edit_profile_twice", op.NewName)
	}
	return yamledit.ReplaceKey(src, yamledit.MappingKeyNode(profiles, op.Name), op.NewName, "profiles."+op.Name)
}

// addLines appends one profile after the last one, lined up with the profiles
// beside it. A file with no profiles: key gets one, and a profiles: key whose
// value was written on its own line is opened for the new entry.
func addLines(src *yamledit.Source, root, profiles *yaml.Node, op AddEdit) error {
	if err := src.Writable(op.Name, "profiles"); err != nil {
		return err
	}
	if yamledit.MappingKeyNode(profiles, op.Name) != nil {
		return i18n.Errorf("error.edit_profile_twice", op.Name)
	}
	if profiles == nil {
		src.Append("profiles:",
			yamledit.Spaces(2)+yamledit.ScalarLiteral(op.Name, 0)+":",
			yamledit.Spaces(4)+"kind: "+yamledit.ScalarLiteral(op.Kind, 0))
		return nil
	}
	if profiles.Style&yaml.FlowStyle != 0 || len(profiles.Content) == 0 {
		// profiles: was written as a flow collection, or with an empty value on
		// its own line: it becomes the key of the new entry below it.
		if profiles.Style&yaml.FlowStyle != 0 {
			return src.Shape("profiles")
		}
		keyNode := yamledit.MappingKeyNode(root, "profiles")
		src.ReplaceLine(keyNode.Line, []string{yamledit.Spaces(yamledit.LeadingSpaces(src.Line(keyNode.Line))) + "profiles:"})
		src.Insert(keyNode.Line,
			yamledit.Spaces(2)+yamledit.ScalarLiteral(op.Name, 0)+":",
			yamledit.Spaces(4)+"kind: "+yamledit.ScalarLiteral(op.Kind, 0))
		return nil
	}
	indent := yamledit.MappingIndent(profiles)
	src.Insert(yamledit.NodeEndLine(profiles),
		yamledit.Spaces(indent)+yamledit.ScalarLiteral(op.Name, 0)+":",
		yamledit.Spaces(indent+2)+"kind: "+yamledit.ScalarLiteral(op.Kind, 0))
	return nil
}

// putKeyLines writes a key's value on its own line, or adds the key below the
// mapping's last line when the mapping has none, lined up with the keys beside
// it.
func putKeyLines(src *yamledit.Source, item *yaml.Node, key, value, label string) error {
	if v := yamledit.MappingValue(item, key); v != nil {
		return yamledit.ReplaceScalar(src, v, value, label, item.Style&yaml.FlowStyle != 0)
	}
	if err := src.Writable(value, label); err != nil {
		return err
	}
	if item.Style&yaml.FlowStyle != 0 {
		// A profile written as a flow mapping ({kind: claude}) is not a shape
		// this editor adds a key to.
		return src.Shape(key)
	}
	src.Insert(yamledit.NodeEndLine(item), yamledit.Spaces(yamledit.MappingIndent(item))+key+": "+yamledit.ScalarLiteral(value, 0))
	return nil
}

func putModelSettingLines(src *yamledit.Source, item *yaml.Node, key string, value *yaml.Node, label string) error {
	flow := item.Style&yaml.FlowStyle != 0
	if value == nil {
		if flow {
			yamledit.RemoveFlowKeyLines(src, item, key)
		} else {
			yamledit.RemoveKeyLines(src, item, key)
		}
		return nil
	}
	old := yamledit.MappingValue(item, key)
	if old == nil && flow {
		line := src.Line(item.Line)
		start := yamledit.ByteColumn(line, item.Column)
		if start >= len(line) || line[start] != '{' {
			return src.Shape(label)
		}
		literal := value.Value
		if value.Tag == "!!str" {
			literal = yamledit.ScalarLiteral(literal, yaml.DoubleQuotedStyle)
		}
		added := key + ": " + literal
		if len(item.Content) > 0 {
			added += ", "
		}
		src.ReplaceLine(item.Line, []string{line[:start+1] + added + line[start+1:]})
		return nil
	}
	if value.Tag == "!!str" {
		return putKeyLines(src, item, key, value.Value, label)
	}
	if old == nil {
		src.Insert(yamledit.NodeEndLine(item), yamledit.Spaces(yamledit.MappingIndent(item))+key+": "+value.Value)
		return nil
	}
	if old.Kind != yaml.ScalarNode || old.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return src.Shape(label)
	}
	line := src.Line(old.Line)
	start := yamledit.ByteColumn(line, old.Column)
	end, ok := yamledit.ScalarEnd(line, start, flow)
	if !ok {
		return src.Shape(label)
	}
	src.ReplaceLine(old.Line, []string{line[:start] + value.Value + line[end:]})
	return nil
}

// orderedEnvPairs is env as the screen shows it, in that order.
func orderedEnvPairs(pairs []settings.EnvPair) []yamledit.Pair {
	out := make([]yamledit.Pair, 0, len(pairs))
	for _, pair := range pairs {
		out = append(out, yamledit.Pair{Key: pair.Key, Value: pair.Value})
	}
	return out
}

// findProfile is the profiles: entry named, and whether the file holds one.
func findProfile(profiles *yaml.Node, name string) (*yaml.Node, bool) {
	if name == "" || profiles == nil || profiles.Kind != yaml.MappingNode {
		return nil, false
	}
	for i := 0; i+1 < len(profiles.Content); i += 2 {
		if strings.TrimSpace(profiles.Content[i].Value) == name {
			return profiles.Content[i+1], true
		}
	}
	return nil, false
}

// renameTree is the rename on the tree: the key keeps its place in the mapping.
func renameTree(profiles *yaml.Node, op RenameEdit) error {
	for i := 0; i+1 < len(profiles.Content); i += 2 {
		key := profiles.Content[i]
		if key.Value == op.Name {
			if op.NewName != op.Name && yamledit.MappingKeyNode(profiles, op.NewName) != nil {
				return i18n.Errorf("error.edit_profile_twice", op.NewName)
			}
			key.Value = op.NewName
			return nil
		}
	}
	return i18n.Errorf("error.edit_no_profile", op.Name)
}

// ensureMapping is the mapping a key holds, making the key and an empty mapping
// when the file has none.
func ensureMapping(root *yaml.Node, key string) *yaml.Node {
	v := yamledit.MappingValue(root, key)
	if v == nil {
		v = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
		return v
	}
	if v.Kind != yaml.MappingNode {
		v.Kind = yaml.MappingNode
		v.Tag = "!!map"
		v.Value = ""
		v.Style = 0
		v.Content = nil
	}
	return v
}

// putValue writes a value for a key of a mapping, taking the key out when the
// value is empty (hergy leaves out an empty args and env).
func putValue(mapping *yaml.Node, key string, value *yaml.Node) {
	if value == nil {
		removeMapKey(mapping, key)
		return
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content[i+1] = value
			return
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

// removeMapKey takes a key and its value out of a mapping.
func removeMapKey(mapping *yaml.Node, key string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i:i], mapping.Content[i+2:]...)
			return
		}
	}
}

// scalarValue is one scalar value.
func scalarValue(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

// seqValue is a sequence's items, or nil when there are none.
func seqValue(items []string) *yaml.Node {
	if len(items) == 0 {
		return nil
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, item := range items {
		seq.Content = append(seq.Content, scalarValue(item))
	}
	return seq
}

// mapValue is a mapping's keys and values, or nil when there are none.
func mapValue(values map[string]string) *yaml.Node {
	if len(values) == 0 {
		return nil
	}
	mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		mapping.Content = append(mapping.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name},
			scalarValue(values[name]))
	}
	return mapping
}
