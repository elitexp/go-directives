package directives

import (
	"fmt"
	"strings"

	"github.com/99designs/gqlgen/graphql"
)

type Directive interface {
	Name() string
	SetFieldContext(ctx *graphql.FieldContext)
}

type BaseDirective struct {
	directiveName string
	fieldContext  *graphql.FieldContext
	args          map[string]any
}

func (d *BaseDirective) SetFieldContext(ctx *graphql.FieldContext) {
	d.fieldContext = ctx
}

func (d *BaseDirective) SetDirectiveArgs(args map[string]any) {
	d.args = args
}

func (d *BaseDirective) SetDirectiveName(name string) {
	d.directiveName = name
}

func (d *BaseDirective) Name() string {
	if d.directiveName != "" {
		return d.directiveName
	}
	if d.fieldContext == nil {
		return ""
	}
	for _, directive := range d.fieldContext.Field.Directives {
		return directive.Name
	}
	return ""
}

func (d *BaseDirective) FieldName() string {
	if d.fieldContext == nil {
		return ""
	}
	return d.fieldContext.Field.Name
}

func (d *BaseDirective) DirectiveArgs() map[string]any {
	if d.args != nil {
		return d.args
	}
	d.args = map[string]any{}
	return d.args
}

func (d *BaseDirective) HasArg(name string) bool {
	_, ok := d.DirectiveArgs()[name]
	return ok
}

func (d *BaseDirective) ArgValue(name string, defaultValue any) any {
	if value, ok := d.DirectiveArgs()[name]; ok {
		return value
	}
	return defaultValue
}

func (d *BaseDirective) GetMethodArgumentParts(argName string) (string, string, error) {
	raw, _ := d.ArgValue(argName, "").(string)
	parts := strings.Split(raw, "@")
	if len(parts) > 2 || len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return "", "", fmt.Errorf("directive '%s' must have an argument '%s' in the form 'ClassName@methodName' or 'ClassName'", d.Name(), argName)
	}
	if len(parts) == 1 || strings.TrimSpace(parts[1]) == "" {
		return parts[0], "__invoke", nil
	}
	return parts[0], parts[1], nil
}
