package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/shu-go/gli/v2"
	"golang.org/x/tools/imports"
)

type globalCmd struct {
	Target   string `cli:"target={package_path}.{struct}" required:"true"`
	Dest     string `cli:"dest=PATH/TO/GENERATED_PACKAGE" default:"newwith"`
	FileName string `cli:"file=FILE_NAME"`

	FO       bool   `cli:"fo" default:"true" help:"Functional Options"`
	FOType   string `cli:"fo-type=TYPE_NAME" default:"Option"`
	FOPrefix string `cli:"fo-prefix" help:"function prefix"`

	Builder       bool   `cli:"builder" help:"Builder"`
	BuilderType   string `cli:"builder-type=TYPE_NAME" default:"Builder"`
	BuilderPrefix string `cli:"builder-prefix" default:"" help:"method prefix"`

	New []string `cli:"new={package_path}.{func}"`

	VerboseOutput bool       `cli:"verbose" default:"false" help:"verbose output"`
	verbose       PrintfType `cli:"-"`
}

func (c *globalCmd) Before(args []string) error {
	if !c.FO && !c.Builder {
		return errors.New("bye")
	}

	if c.FileName != "" {
		if !strings.HasSuffix(c.FileName, ".go") {
			c.FileName += ".go"
		}
	}

	c.verbose = noprintf
	if c.VerboseOutput {
		c.verbose = printf
	}

	return nil
}

var re = regexp.MustCompile(`(\S+)?\.(\S+)`)

// return pkgPath, name
func splitTarget(s string) (string, string, string) {
	if !re.MatchString(s) {
		return ".", "", s
	}

	subs := re.FindStringSubmatch(s)
	pkgPath := subs[1]
	_, pkgName := path.Split(pkgPath)
	if pkgPath == "" {
		pkgPath = "."
	}
	name := subs[2]

	return pkgPath, pkgName, name
}

func qualify(pkgName, name string) string {
	var ptr string
	if strings.HasPrefix(pkgName, "*") {
		ptr = "*"
	}
	pkgName = strings.TrimPrefix(pkgName, "*")
	if pkgName == "" {
		return ptr + name
	}
	return ptr + pkgName + "." + name
}

func surrounded(begin, s, end string) string {
	if s == "" {
		return ""
	}

	return begin + s + end
}

func (c globalCmd) Run() error {
	tgtPkgPath, tgtPkgName, tgtName := splitTarget(c.Target)
	c.verbose("target: pkgPath=%q%s, name=%q\n", tgtPkgPath, surrounded(" (", tgtPkgName, ")"), tgtName)

	if c.FileName == "" {
		pkg := tgtPkgPath
		pkg = strings.ReplaceAll(pkg, "../", "")
		pkg = strings.ReplaceAll(pkg, "./", "")
		pkg = strings.ReplaceAll(pkg, "/", "__")
		pkg = strings.ReplaceAll(pkg, ".", "_")

		c.FileName = fmt.Sprintf("%s___%s.go", pkg, tgtName)
	}

	tgtObj := FindType[*types.Struct](tgtPkgPath, tgtName)
	if tgtObj == nil {
		return fmt.Errorf("%s not found", c.Target)
	}
	tgtPkgFullPath := strings.TrimSuffix(tgtObj.Type().String(), "."+tgtObj.Name())

	type nameAndType struct {
		Name string

		PkgPath string
		PkgName string
		Type    string

		Replaced bool
		Pointer  bool
	}
	type newFunc struct {
		PkgFullPath string
		PkgPath     string
		PkgName     string

		Name string

		TypeParams []nameAndType
		Params     []nameAndType
		Results    []nameAndType
	}
	newFuncs := make([]newFunc, 0, len(c.New))
	for _, n := range c.New {
		newPkgPath, newPkgName, newName := splitTarget(n)
		c.verbose("new: pkgPath=%q (%s), name=%q\n", newPkgPath, newPkgName, newName)

		obj := FindType[*types.Signature](newPkgPath, newName)
		if obj == nil {
			return fmt.Errorf("%s not found", c.New)
		}
		newPkgFullPath := strings.TrimSuffix(obj.Type().String(), "."+obj.Name())

		sig := obj.Type().Underlying().(*types.Signature)
		nf := newFunc{
			PkgFullPath: newPkgFullPath,
			PkgPath:     newPkgPath,
			PkgName:     newPkgName,
			Name:        newName,
		}
		for p := range sig.TypeParams().TypeParams() {
			pkgpath, pkgname, name := splitTarget(p.Constraint().String())
			nt := nameAndType{
				Name:    p.Obj().Name(),
				PkgPath: pkgpath,
				PkgName: pkgname,
				Type:    name,
			}
			if strings.HasPrefix(pkgpath, "*") {
				nt.PkgName = "*" + nt.PkgName
			}
			nf.TypeParams = append(nf.TypeParams, nt)
		}
		for p := range sig.Params().Variables() {
			pkgpath, pkgname, name := splitTarget(p.Type().String())
			nt := nameAndType{
				Name:    p.Name(),
				PkgPath: pkgpath,
				PkgName: pkgname,
				Type:    name,
			}
			if strings.HasPrefix(pkgpath, "*") {
				nt.PkgName = "*" + nt.PkgName
			}

			if strings.TrimPrefix(nt.PkgPath, "*") == tgtPkgPath && nt.Type == tgtName {
				nt.Replaced = true

				if strings.HasPrefix(nt.PkgPath, "*") {
					nt.Pointer = true
				}
			}

			nf.Params = append(nf.Params, nt)
		}
		for r := range sig.Results().Variables() {
			pkgpath, pkgname, name := splitTarget(r.Type().String())
			nt := nameAndType{
				Name:    r.Name(),
				PkgPath: pkgpath,
				PkgName: pkgname,
				Type:    name,
			}
			if strings.HasPrefix(pkgpath, "*") {
				nt.PkgName = "*" + nt.PkgName
			}
			nf.Results = append(nf.Results, nt)
		}
		newFuncs = append(newFuncs, nf)
	}

	if err := os.MkdirAll(c.Dest, os.ModeDir); err != nil {
		return fmt.Errorf("mkdir %s: %w", c.Dest, err)
	}

	templ := template.Must(template.New("").
		Funcs(map[string]any{
			"typename": func(typ types.Type) string {
				return strings.ReplaceAll(typ.String(), tgtPkgFullPath, tgtPkgName)
			},
			"qualify": qualify,
			"lower":   strings.ToLower,
			"verbose": func(msg string) string { c.verbose("%s\n", msg); return "" },
		}).
		Parse(`// Code generated by github.com/shu-go/newwith; DO NOT EDIT.

package {{.dest}}


{{/* to be formatted */}}
{{if .fo}}
	{{verbose (print "fo " .fo_type) -}}
	type {{.fo_type}} func(*{{qualify .tgt_pkgname .tgt_name}})
	{{range .struct.Fields}}{{if .Exported}}
		{{verbose (print "fo   " $.fo_prefix .Name) -}}
		func {{$.fo_prefix}}{{.Name}}(v {{.Type | typename}}) {{$.fo_type}} {
			return func(o *{{qualify $.tgt_pkgname $.tgt_name}}) {
				o.{{.Name}} = v
			}
		}
	{{end}}{{end}}

	{{range .news}}
		{{verbose (print "fo " .Name) -}}
		{{$name := ""}}
		func {{.Name}}(
			{{- range .Params}}{{if .Replaced}}{{lower $.fo_type}}...{{$.fo_type}}{{$name = .Name}},{{else}}{{.Name}} {{qualify .PkgName .Type}}, {{end}}{{end -}}
		) (
			{{- range .Results}} {{.Name}} {{qualify .PkgName .Type}}, {{end -}}
		) {
			var {{$name}} *{{qualify $.tgt_pkgname $.tgt_name}}
			for _, o := range {{lower $.fo_type}} {
				if {{$name}} == nil {
					{{$name}} = &{{qualify $.tgt_pkgname $.tgt_name}}{}
				}
				o({{$name}})
			}
			return {{qualify .PkgName .Name}}(
				{{range .Params -}}
					{{if .Replaced}}{{$name}}{{else}}{{.Name}}{{end}},
				{{end}}
			)
		}
	{{end}}
{{end}}

{{if .builder}}
	{{verbose (print "builder " .builder_type) -}}
	type {{.builder_type}} struct {
		{{qualify .tgt_pkgname .tgt_name}}

		changed bool
	}
	{{range .struct.Fields}}{{if .Exported}}
		{{verbose (print "builder   " $.builder_prefix .Name) -}}
		func (b {{$.builder_type}}){{$.builder_prefix}}{{.Name}}(v {{.Type | typename}}) {{$.builder_type}} {
			b.{{$.tgt_name}}.{{.Name}} = v
			b.changed = true
			return b
		}
	{{end}}{{end}}

	{{verbose (print "builder   Build") -}}
	func (b {{$.builder_type}})Build() {{qualify $.tgt_pkgname $.tgt_name}} {
		return b.{{$.tgt_name}}
	}

	{{range .news}}
		{{verbose (print "builder   " .Name) -}}
		{{$pointer := false}}
		func (b {{$.builder_type}}){{.Name}}(
			{{- range .Params}}{{if .Replaced}}{{$pointer = .Pointer}}{{else}}{{.Name}} {{qualify .PkgName .Type}}, {{end}}{{end -}}
		) (
			{{range .Results}} {{.Name}} {{qualify .PkgName .Type}}, {{end}}
		) {
			{{if $pointer -}}
				var built *{{qualify $.tgt_pkgname $.tgt_name}}
				if b.changed { temp := b.Build(); built = &temp }
			{{else -}}
				built := b.Build()
			{{end}}
			return {{qualify .PkgName .Name}}(
				{{range .Params -}}
					{{if .Replaced -}}
						built,
					{{else -}}
						{{.Name}},
					{{end -}}
				{{end -}}
			)
		}
	{{end}}
{{end}}
	`))

	buf := bytes.Buffer{}
	err := templ.Execute(&buf, map[string]any{
		"dest":        path.Base(c.Dest),
		"tgt_pkgname": tgtPkgName,
		"tgt_name":    tgtName,

		"fo":        c.FO,
		"fo_type":   c.FOType,
		"fo_prefix": c.FOPrefix,

		"builder":        c.Builder,
		"builder_type":   c.BuilderType,
		"builder_prefix": c.BuilderPrefix,

		"struct": tgtObj.Type().Underlying().(*types.Struct),

		"news": newFuncs,
	})
	if err != nil {
		return err
	}

	filePath := filepath.Join(c.Dest, c.FileName)

	data := buf.Bytes()

	data2, err := format.Source(data)
	if err != nil {
		//return fmt.Errorf("format %s: %w", filePath, err)
		fmt.Fprintf(os.Stderr, "format %s: %s\n", filePath, err)
	} else {
		data = data2
	}

	data2, err = imports.Process(filePath, data, nil)
	if err != nil {
		//return fmt.Errorf("import %s: %w", filePath, err)
		fmt.Fprintf(os.Stderr, "import %s: %s\n", filePath, err)
	} else {
		data = data2
	}

	err = os.WriteFile(filePath, data, os.ModePerm)
	if err != nil {
		return fmt.Errorf("write %s: %w", filePath, err)
	}

	return nil
}

////////////////////////////////////////////////////////////////////////////////

type PrintfType func(string, ...any)

func printf(format string, a ...any) {
	if !strings.HasSuffix(format, "\n") {
		format += "\n"
	}
	fmt.Fprintf(os.Stderr, format, a...)
}

func noprintf(string, ...any) {}

////////////////////////////////////////////////////////////////////////////////

// Version is app version
var Version string

func main() {
	app := gli.NewWith(&globalCmd{})
	app.Name = "newwith"
	app.Desc = "golang code generator: Functional Options, Builders, and New() wrappers"
	app.Version = Version
	app.Usage = `  newwith [Options]...
  //go:generate newwith [Options]...

Examples:
	# slog.HandlerOptions
	newwith --dest=./slognw --file=handleroptions.go --target log/slog.HandlerOptions --fo --fo-prefix=With --fo-type=HandlerFO --builder --builder-type=HandlerBuilder --new log/slog.NewTextHandler --new log/slog.NewJSONHandler
	
	# my struct AAA
	newwith --dest=./newwith_test --file=aaa.go --target .AAA --fo-type=AAAOption
`
	app.Copyright = "(C) 2026 Shuhei Kubota"
	if err := app.Run(os.Args); err != nil {
		os.Exit(1)
	}
}
