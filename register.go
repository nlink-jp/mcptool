package mcptool

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
)

// Add registers a tool whose arguments are decoded into A before h runs
// (design §2.2, §2.3). A is a struct whose json field names are exactly the
// schema's properties.
func Add[A any](s *Server, t Tool, h func(ctx context.Context, args A) (any, error)) error {
	sch, err := parseSchema(t.InputSchema)
	if err != nil {
		return err
	}
	dec, err := newDecoder(sch, reflect.TypeOf((*A)(nil)).Elem())
	if err != nil {
		return err
	}
	return s.register(t, func(ctx context.Context, raw json.RawMessage) (any, error) {
		v, err := dec.decode(raw, Meta(ctx))
		if err != nil {
			return nil, err
		}
		return h(ctx, *v.Interface().(*A))
	})
}

// AddNoArgs registers a tool that takes no arguments; any argument name is
// refused (design §2.2 rule 4, §2.3).
func AddNoArgs(s *Server, t Tool, h func(ctx context.Context) (any, error)) error {
	sch, err := parseSchema(t.InputSchema)
	if err != nil {
		return err
	}
	if len(sch.props) > 0 {
		return errors.New("mcptool: a tool without arguments declares properties")
	}
	return s.register(t, func(ctx context.Context, raw json.RawMessage) (any, error) {
		m, err := readObject(raw)
		if err != nil {
			return nil, err
		}
		if names := sortedKeys(m); len(names) > 0 {
			return nil, unknownArgument(names[0])
		}
		return h(ctx)
	})
}

// AddRaw registers a tool whose handler takes its arguments undecoded. The
// schema is checked as for Add (design §2.2 rules 1 and 2).
func AddRaw(s *Server, t Tool, h func(ctx context.Context, args json.RawMessage) (any, error)) error {
	if _, err := parseSchema(t.InputSchema); err != nil {
		return err
	}
	return s.register(t, h)
}
