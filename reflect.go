package nicecmd

import (
	"encoding"
	"fmt"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	// optPersistent adds the flag to the persistent flag set instead of the command flag set.
	// Persistent flags are a Cobra feature where the parameter is allowed to appear anywhere, not
	// just at the parent command that defined it.
	optPersistent = "persistent"

	// optRequired marks a flag as required
	optRequired = "required"

	// optHidden hides a flag entirely from usage
	optHidden = "hidden"

	// optSecret marks a flag's value as secret, which hides only its value from usage lines
	optSecret = "secret"
)

const (
	encodingBase64 = "base64"
	encodingCSV    = "csv"
	encodingCount  = "count"
	encodingHex    = "hex"
	encodingRaw    = "raw"
)

const (
	// annotationEnv stores the environment variable's name to which the flag is bound.
	annotationEnv = "nicecmd_env"

	// annotationSecret is set for flags that have optSecret set
	annotationSecret = "nicecmd_secret"
)

type config struct {
	EnvPrefix string
}

type Option func(*config)

// WithEnvPrefix sets a prefix to prepend to env vars, separated by an underscore. For sub-structs,
// the prefix is further extended with the screaming snake case of the field name under which the
// struct is embedded.
// When no prefix is set, then environment variables are unavailable unless set explicitly.
func WithEnvPrefix(prefix string) Option {
	if prefix == "" {
		panic("env prefix must not be empty")
	}
	if strings.ToUpper(prefix) != prefix {
		panic("env prefix must be all uppercase")
	}
	if strings.HasSuffix(prefix, "_") {
		panic("env prefix must not end with an underscore, it is added automatically")
	}
	return func(cfg *config) {
		cfg.EnvPrefix = prefix + "_"
	}
}

// BindConfig maps fields of cfg to flag sets of cmd. A field's value is set with the following
// precedence: Explicit flag, environment variable, then whatever is already set in cfg.
//
// Struct tags:
//   - flag: Set of the flags defined above, separated by commas.
//   - param: "foo,f" for --foo=bar or -f x. Defaults to kebab-case of field name, long opt only.
//   - encoding: Type-specific encoding, e.g. "base64" for []byte.
//   - env: Environment variable name, "-" for none, defaults to prefixed screaming snake case.
//   - usage: Flag usage string. Environment variable name is appended if set.
func BindConfig(cmd *cobra.Command, cfg any, opts ...Option) {
	var bindCfg config
	for _, opt := range opts {
		opt(&bindCfg)
	}
	if bindCfg.EnvPrefix != "" {
		if cmd.Annotations == nil {
			cmd.Annotations = map[string]string{annotationEnv: bindCfg.EnvPrefix}
		} else {
			cmd.Annotations[annotationEnv] = bindCfg.EnvPrefix
		}
	}
	v := reflect.ValueOf(cfg)
	if v.Kind() != reflect.Ptr || v.Elem().Kind() != reflect.Struct {
		panic("cfg must be a struct pointer")
	}
	recurseStruct(v.Elem(), cmd, "", bindCfg.EnvPrefix, fieldOpts{})
}

func recurseStruct(
	struct_ reflect.Value,
	cmd *cobra.Command,
	paramPrefix, envPrefix string,
	parentOpts fieldOpts,
) {
	structType := struct_.Type()
	for i := 0; i < structType.NumField(); i++ {
		structField := structType.Field(i)
		tags := getFieldTags(paramPrefix, envPrefix, structField)
		opts := tags.Opts().Or(parentOpts)
		value := struct_.Field(i)

		if flag := cmd.Flag(tags.name); flag != nil {
			panic(fmt.Sprintf("flag %q for field %v of struct %v already exists in tree",
				tags.name, structField.Name, structType.Name()))
		}

		var fs *pflag.FlagSet
		if opts.persistent {
			fs = cmd.PersistentFlags()
		} else {
			fs = cmd.Flags()
		}

		// Register with flag set
		// If I happened to miss a type that is supported by spf13/pflag, please let me know and
		// I'll add it here. However, custom or other stdlib types won't be supported directly by
		// matching their type here, as that would require adding additional packages.
		in := value.Addr().Interface()
		switch p := in.(type) {
		case *bool:
			fs.BoolVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *[]bool:
			fs.BoolSliceVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *[]byte:
			switch tags.encoding {
			case encodingBase64:
				fs.BytesBase64VarP(p, tags.name, tags.abbrev, *p, tags.usage)
			case encodingHex:
				fs.BytesHexVarP(p, tags.name, tags.abbrev, *p, tags.usage)
			default:
				panic(fmt.Errorf(`expected encoding:"base64" or encoding:"hex" for bytes slice %q, got encoding %q`, tags.name, tags.encoding))
			}
		case *int:
			switch tags.encoding {
			case "":
				fs.IntVarP(p, tags.name, tags.abbrev, *p, tags.usage)
			case encodingCount:
				fs.CountVarP(p, tags.name, tags.abbrev, tags.usage)
				if tags.HasEnv() {
					panic(fmt.Errorf(`count encoding for %q requires env:"-", cannot count env vars`, tags.name))
				}
			default:
				panic(fmt.Errorf(`expected no encoding or encoding:"count" for int %q, got encoding %q`, tags.name, tags.encoding))
			}
		case *[]int:
			fs.IntSliceVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *int8:
			fs.Int8VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *int16:
			fs.Int16VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *int32:
			fs.Int32VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *[]int32:
			fs.Int32SliceVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *int64:
			fs.Int64VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *[]int64:
			fs.Int64SliceVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *uint:
			fs.UintVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *[]uint:
			fs.UintSliceVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *uint8:
			fs.Uint8VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *uint16:
			fs.Uint16VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *uint32:
			fs.Uint32VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *uint64:
			fs.Uint64VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *float32:
			fs.Float32VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *[]float32:
			fs.Float32SliceVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *float64:
			fs.Float64VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *[]float64:
			fs.Float64SliceVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *string:
			fs.StringVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *[]string:
			// NB: There also is StringArrayVarP, which has nothing to do with arrays, but avoids
			// splitting the string value by commas and appends repeated commands to the slice
			// instead. This is usually desirable, but does not work with environment variables,
			// which can only be set once. Thus default to StringSliceVarP.
			switch tags.encoding {
			case "", encodingCSV:
				fs.StringSliceVarP(p, tags.name, tags.abbrev, *p, tags.usage)
			case encodingRaw:
				fs.StringArrayVarP(p, tags.name, tags.abbrev, *p, tags.usage)
				if tags.HasEnv() {
					panic(fmt.Errorf(`encoding:"raw" for string slice %q requires env:"-"`, tags.name))
				}
			default:
				panic(fmt.Errorf(`expected encoding:"csv" or encoding:"raw" for string slice %q, got encoding %q`, tags.name, tags.encoding))
			}
		case *map[string]int:
			fs.StringToIntVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *map[string]int64:
			fs.StringToInt64VarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *map[string]string:
			fs.StringToStringVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *time.Duration:
			fs.DurationVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *[]time.Duration:
			fs.DurationSliceVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *net.IP:
			fs.IPVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *net.IPMask:
			fs.IPMaskVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		case *net.IPNet:
			fs.IPNetVarP(p, tags.name, tags.abbrev, *p, tags.usage)
		default:
			if customValue, ok := useCustomValue(value); ok {
				// Give precedence to anything registered via RegisterType, any undesired parsing
				// behavior of third-party libraries can be overridden.
				fs.VarP(customValue, tags.name, tags.abbrev, tags.usage)
			} else if flagValue, ok := in.(pflag.Value); ok {
				// A bunch of libraries, such as K8s, use pflag.Value for various types that also
				// get used as flags with Cobra in frontend tools. This is a catch-all for those.
				fs.VarP(flagValue, tags.name, tags.abbrev, tags.usage)
			} else if decoder, encoder, ok := getTextDecoderEncoder(in); ok {
				// Not using TextVarP, because it shows the Go type (*time.Time) in usage.
				textValue := &textWrap{decoder: decoder, encoder: encoder}
				fs.VarP(textValue, tags.name, tags.abbrev, tags.usage)
			} else if value.Kind() == reflect.Struct && value.Type().NumField() > 0 {
				// Recurse into sub-structs
				if structField.Anonymous {
					recurseStruct(value, cmd, paramPrefix, envPrefix, opts)
				} else {
					var nextEnv string
					if tags.HasEnv() {
						nextEnv = tags.env + "_"
					}
					recurseStruct(value, cmd, tags.name+"-", nextEnv, opts)
				}
				continue
			} else {
				panic(fmt.Errorf("unsupported field type %T", p))
			}
		}

		flag := fs.Lookup(tags.name)
		if flag == nil {
			panic(fmt.Sprintf("flag %q not found after it was added", tags.name))
		}

		if opts.required {
			if err := cobra.MarkFlagRequired(fs, flag.Name); err != nil {
				panic(fmt.Errorf("failed to mark flag %q as required: %w", tags.name, err))
			}
		}

		flag.Hidden = opts.hidden

		if opts.secret {
			if err := fs.SetAnnotation(flag.Name, annotationSecret, []string{"true"}); err != nil {
				panic(fmt.Errorf("failed to set secret annotation for %q: %w", tags.name, err))
			}
		}

		if tags.HasEnv() {
			if err := fs.SetAnnotation(flag.Name, annotationEnv, []string{tags.env}); err != nil {
				panic(fmt.Errorf("failed to set env annotation for %q: %w", tags.name, err))
			}
		}
	}
}

type fieldOpts struct {
	persistent bool
	required   bool
	hidden     bool
	secret     bool
}

func (opts fieldOpts) Or(other fieldOpts) (result fieldOpts) {
	result.persistent = opts.persistent || other.persistent
	result.required = opts.required || other.required
	result.hidden = opts.hidden || other.hidden
	result.secret = opts.secret || other.secret
	return
}

type fieldTags struct {
	name     string
	abbrev   string
	opts     []string
	env      string
	encoding string
	usage    string
}

func getFieldTags(paramPrefix, envPrefix string, field reflect.StructField) (tags fieldTags) {
	tags.name, tags.abbrev, _ = strings.Cut(field.Tag.Get("param"), ",")
	if len(tags.name) == 1 {
		if tags.abbrev != "" {
			panic(fmt.Sprintf("param for flag %q must be at least two characters", tags.name))
		}
		tags.abbrev = tags.name
		tags.name = ""
	}
	if tags.name == "" {
		tags.name = paramPrefix + slug(field.Name, '-')
	} else {
		tags.name = paramPrefix + tags.name
	}
	if len(tags.abbrev) > 1 {
		panic(fmt.Sprintf("abbreviation %q for flag %q must be a single character", tags.abbrev, tags.name))
	}

	tags.opts = strings.Split(field.Tag.Get("flag"), ",")
	for _, opt := range tags.opts {
		switch opt {
		default:
			panic(fmt.Sprintf("unknown option %q for flag %q", opt, tags.name))
		case "", optPersistent, optRequired, optHidden, optSecret:
		}
	}

	tags.env = field.Tag.Get("env")
	if tags.env == "" {
		if envPrefix == "" {
			tags.env = "-"
		} else {
			tags.env = envPrefix + screamingSnake(field.Name)
		}
	} else if upper := screamingSnake(tags.env); tags.env != "-" && tags.env != upper {
		panic(fmt.Sprintf("env tag %q for flag %q must be in SCREAMING_SNAKE_CASE (%q)", tags.env, tags.name, upper))
	}

	tags.encoding = field.Tag.Get("encoding")
	switch tags.encoding {
	default:
		panic(fmt.Sprintf("unknown encoding %q for flag %q", tags.encoding, tags.name))
	case "", encodingBase64, encodingCSV, encodingCount, encodingHex, encodingRaw:
	}

	tags.usage = field.Tag.Get("usage")

	return
}

func (ft fieldTags) hasOption(name string) bool {
	return slices.Contains(ft.opts, name)
}

func (ft fieldTags) Opts() (opts fieldOpts) {
	opts.persistent = ft.hasOption(optPersistent)
	opts.required = ft.hasOption(optRequired)
	opts.hidden = ft.hasOption(optHidden)
	opts.secret = ft.hasOption(optSecret)
	return
}

func (ft fieldTags) HasEnv() bool {
	return ft.env != "-"
}

func getTextDecoderEncoder(in any) (encoding.TextUnmarshaler, encoding.TextMarshaler, bool) {
	if decoder, ok := in.(encoding.TextUnmarshaler); ok {
		if encoder, ok := in.(encoding.TextMarshaler); ok {
			return decoder, encoder, true
		}
	}
	return nil, nil, false
}

var _ pflag.Value = &textWrap{}

// textWrap implements pflag.Value for types that support text marshalling.
type textWrap struct {
	decoder encoding.TextUnmarshaler
	encoder encoding.TextMarshaler
}

func (tw *textWrap) Set(value string) error {
	return tw.decoder.UnmarshalText([]byte(value))
}

func (tw *textWrap) String() string {
	text, err := tw.encoder.MarshalText()
	if err != nil {
		return ""
	}
	return string(text)
}

// Type returns the placeholder for the flag's value in usage.
func (tw *textWrap) Type() string {
	switch tw.decoder.(type) {
	case *netip.Addr:
		return "addr"
	case *netip.AddrPort:
		return "addr:port"
	case *netip.Prefix:
		return "addr/bits"
	case *time.Time:
		return "time"
	default:
		return "text"
	}
}
