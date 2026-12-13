package db

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.einride.tech/aip/filtering"
	"go.einride.tech/aip/ordering"
	expr "google.golang.org/genproto/googleapis/api/expr/v1alpha1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"git.neds.sh/matty/entain/racing/proto/racing"
)

// ErrInvalidArgument is wrapped by every error caused by a bad filter or
// order_by, so callers can map it to codes.InvalidArgument.
var ErrInvalidArgument = errors.New("invalid argument")

func invalidArgf(format string, a ...interface{}) error {
	return fmt.Errorf("%w: %s", ErrInvalidArgument, fmt.Sprintf(format, a...))
}

// raceColumns maps Race proto field names to the SQL expressions that produce
// them: a races table column, or for derived fields such as status, the same
// expression the list query selects. Only these fields can be filtered or
// ordered on.
var raceColumns = map[string]string{
	"id":                    "id",
	"meeting_id":            "meeting_id",
	"name":                  "name",
	"number":                "number",
	"visible":               "visible",
	"advertised_start_time": "advertised_start_time",
	"status":                raceStatusSQL,
}

// raceSchema is built once from the Race proto descriptor.
var raceSchema = mustQuerySchema(&racing.Race{}, raceColumns)

// sqliteDateTime is the layout SQLite's datetime() returns, always in UTC, so
// values in this layout compare correctly as text.
const sqliteDateTime = "2006-01-02 15:04:05"

// querySchema turns AIP-160 filters and AIP-132 order_by strings into SQL for
// one proto message and its table.
type querySchema struct {
	message      proto.Message
	columns      map[string]string
	declarations *filtering.Declarations
	// timestamps marks fields whose proto type is google.protobuf.Timestamp.
	// They are stored as RFC 3339 text that may carry different UTC offsets,
	// so they are compared and sorted through SQLite's datetime().
	timestamps map[string]bool
}

func mustQuerySchema(msg proto.Message, columns map[string]string) *querySchema {
	s, err := newQuerySchema(msg, columns)
	if err != nil {
		panic(err)
	}
	return s
}

// newQuerySchema uses proto reflection to check that every mapped column is a
// real field on msg, to find timestamp fields, and to declare each field to
// the filter type-checker with the type from its proto definition.
func newQuerySchema(msg proto.Message, columns map[string]string) (*querySchema, error) {
	desc := msg.ProtoReflect().Descriptor()

	fields := make([]string, 0, len(columns))
	timestamps := make(map[string]bool)
	for name := range columns {
		fd := desc.Fields().ByName(protoreflect.Name(name))
		if fd == nil {
			return nil, fmt.Errorf("column mapping for %q: %s has no such field", name, desc.FullName())
		}
		if fd.Kind() == protoreflect.MessageKind && fd.Message().FullName() == "google.protobuf.Timestamp" {
			timestamps[name] = true
		}
		fields = append(fields, name)
	}
	sort.Strings(fields)

	opts := []filtering.DeclarationOption{
		filtering.DeclareStandardFunctions(),
		// The parser reads true and false as identifiers rather than values,
		// so declare them as booleans for the type-checker. value() turns them
		// back into bool arguments.
		filtering.DeclareIdent("true", filtering.TypeBool),
		filtering.DeclareIdent("false", filtering.TypeBool),
	}
	opts = append(opts, filtering.DeclareProtoMessageIdents(msg, filtering.WithFilterableFields(fields...))...)

	declarations, err := filtering.NewDeclarations(opts...)
	if err != nil {
		return nil, fmt.Errorf("declaring filterable fields of %s: %w", desc.FullName(), err)
	}

	// DeclareProtoMessageIdents silently skips kinds it can't handle (lists,
	// maps), so make sure every mapped field was actually declared.
	for _, name := range fields {
		if _, ok := declarations.LookupIdent(name); !ok {
			return nil, fmt.Errorf("field %q of %s cannot be declared as filterable", name, desc.FullName())
		}
	}

	return &querySchema{message: msg, columns: columns, declarations: declarations, timestamps: timestamps}, nil
}

// column returns the SQL expression for a field. Mapped expressions are
// inserted as written; they come from code, never from the request.
func (s *querySchema) column(field string) string {
	if s.timestamps[field] {
		return "datetime(" + s.columns[field] + ")"
	}
	return s.columns[field]
}

// where translates an AIP-160 filter into a SQL condition and its bind
// arguments. An empty filter returns an empty condition.
func (s *querySchema) where(filter string) (string, []interface{}, error) {
	if filter == "" {
		return "", nil, nil
	}

	// Parse and type-check as separate steps (as filtering.ParseFilterString
	// does) so the parsed tree can be checked for clearer errors in between.
	var parser filtering.Parser
	parser.Init(filter)
	parsed, err := parser.Parse()
	if err != nil {
		return "", nil, invalidArgf("filter: %s", filterErrorMessage(err))
	}

	if err := s.checkIdents(parsed.GetExpr()); err != nil {
		return "", nil, err
	}

	var checker filtering.Checker
	checker.Init(parsed.GetExpr(), parsed.GetSourceInfo(), s.declarations)
	checked, err := checker.Check()
	if err != nil {
		return "", nil, invalidArgf("filter: %s", filterErrorMessage(err))
	}

	var args []interface{}
	cond, err := s.condition(checked.GetExpr(), &args)
	if err != nil {
		return "", nil, err
	}

	return cond, args, nil
}

// checkIdents gives clearer errors than the type-checker for two cases: terms
// written side by side without AND or OR (which the parser joins with an
// internal FUZZY function), and fields that exist on the proto message but
// have no column to filter on.
func (s *querySchema) checkIdents(e *expr.Expr) error {
	desc := s.message.ProtoReflect().Descriptor()

	var err error
	filtering.Walk(func(curr, _ *expr.Expr) bool {
		if curr.GetCallExpr().GetFunction() == filtering.FunctionFuzzyAnd {
			err = invalidArgf("filter: terms must be joined with AND or OR")
			return false
		}
		name := curr.GetIdentExpr().GetName()
		if _, ok := s.columns[name]; !ok && desc.Fields().ByName(protoreflect.Name(name)) != nil {
			err = invalidArgf("filter: field %q cannot be used for filtering", name)
			return false
		}
		return true
	}, e)

	return err
}

// positionedError matches the parse and lex errors from the filtering
// package, which carry a message and the position it applies to.
type positionedError interface {
	Message() string
	Position() filtering.Position
}

// filterErrorMessage turns a filtering error into one line. Parse errors print
// as a multi-line caret diagram, so use the innermost message and position.
func filterErrorMessage(err error) string {
	var innermost positionedError
	for e := err; e != nil; e = errors.Unwrap(e) {
		if pe, ok := e.(positionedError); ok {
			innermost = pe
		}
	}
	if innermost != nil {
		return fmt.Sprintf("%s (at %s)", innermost.Message(), innermost.Position())
	}

	// Type-check errors nest a "check call expr: " prefix per level.
	return strings.ReplaceAll(err.Error(), "check call expr: ", "")
}

func (s *querySchema) condition(e *expr.Expr, args *[]interface{}) (string, error) {
	call := e.GetCallExpr()
	if call == nil {
		// A bare value or field name. AIP-160 allows these as a fuzzy search
		// across fields, which this service doesn't offer.
		return "", invalidArgf("filter: bare terms are not supported, compare a field with a value (e.g. visible = true)")
	}

	switch fn := call.GetFunction(); fn {
	case filtering.FunctionAnd, filtering.FunctionOr:
		parts := make([]string, 0, len(call.GetArgs()))
		for _, arg := range call.GetArgs() {
			part, err := s.condition(arg, args)
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}
		// Parenthesise every group: AIP-160 binds OR tighter than AND, the
		// reverse of SQL, so the parsed tree's grouping must be kept.
		return "(" + strings.Join(parts, " "+fn+" ") + ")", nil

	case filtering.FunctionNot:
		if len(call.GetArgs()) != 1 {
			return "", invalidArgf("filter: NOT takes one expression")
		}
		inner, err := s.condition(call.GetArgs()[0], args)
		if err != nil {
			return "", err
		}
		return "(NOT " + inner + ")", nil

	case filtering.FunctionEquals, filtering.FunctionNotEquals,
		filtering.FunctionLessThan, filtering.FunctionLessEquals,
		filtering.FunctionGreaterThan, filtering.FunctionGreaterEquals:
		return s.comparison(fn, call.GetArgs(), args)

	case filtering.FunctionFuzzyAnd:
		return "", invalidArgf("filter: terms must be joined with AND or OR")

	default:
		return "", invalidArgf("filter: operator or function %q is not supported", fn)
	}
}

func (s *querySchema) comparison(op string, operands []*expr.Expr, args *[]interface{}) (string, error) {
	if len(operands) != 2 {
		return "", invalidArgf("filter: %s takes two operands", op)
	}

	field := operands[0].GetIdentExpr().GetName()
	if _, ok := s.columns[field]; !ok {
		// The type-checker has already rejected unknown fields, so this is a
		// comparison without a field on the left-hand side.
		return "", invalidArgf("filter: the left-hand side of %s must be a field name", op)
	}

	value, err := s.value(field, operands[1])
	if err != nil {
		return "", err
	}
	*args = append(*args, value)

	return s.column(field) + " " + op + " ?", nil
}

// value returns the bind argument for the right-hand side of a comparison.
func (s *querySchema) value(field string, e *expr.Expr) (interface{}, error) {
	// timestamp("...") is the explicit form of a timestamp literal.
	if call := e.GetCallExpr(); call != nil && call.GetFunction() == filtering.FunctionTimestamp && len(call.GetArgs()) == 1 {
		e = call.GetArgs()[0]
	}

	switch e.GetIdentExpr().GetName() {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}

	c := e.GetConstExpr()
	if c == nil {
		return nil, invalidArgf("filter: the right-hand side of a comparison on %s must be a value", field)
	}

	switch v := c.GetConstantKind().(type) {
	case *expr.Constant_Int64Value:
		return v.Int64Value, nil
	case *expr.Constant_Uint64Value:
		return v.Uint64Value, nil
	case *expr.Constant_DoubleValue:
		return v.DoubleValue, nil
	case *expr.Constant_BoolValue:
		return v.BoolValue, nil
	case *expr.Constant_StringValue:
		if s.timestamps[field] {
			t, err := time.Parse(time.RFC3339Nano, v.StringValue)
			if err != nil {
				return nil, invalidArgf("filter: %s must be an RFC 3339 timestamp, got %q", field, v.StringValue)
			}
			return t.UTC().Format(sqliteDateTime), nil
		}
		if strings.Contains(v.StringValue, "*") {
			return nil, invalidArgf("filter: wildcards are not supported in %s", field)
		}
		return v.StringValue, nil
	default:
		return nil, invalidArgf("filter: unsupported value for %s", field)
	}
}

// orderBy translates an AIP-132 order_by string into a SQL ORDER BY list. An
// empty order_by returns an empty list.
func (s *querySchema) orderBy(orderBy string) (string, error) {
	var o ordering.OrderBy
	if err := o.UnmarshalString(orderBy); err != nil {
		return "", invalidArgf("order_by: %v", err)
	}

	// Reflection check that every path names a field on the proto message.
	if err := o.ValidateForMessage(s.message); err != nil {
		return "", invalidArgf("order_by: %v", err)
	}

	terms := make([]string, 0, len(o.Fields))
	for _, f := range o.Fields {
		// A real proto field, but not one stored in a sortable column.
		if _, ok := s.columns[f.Path]; !ok {
			return "", invalidArgf("order_by: field %q cannot be used for ordering", f.Path)
		}

		dir := "ASC"
		if f.Desc {
			dir = "DESC"
		}
		terms = append(terms, s.column(f.Path)+" "+dir)
	}

	return strings.Join(terms, ", "), nil
}
