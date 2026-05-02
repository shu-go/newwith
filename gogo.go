package main

import (
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

// pkgPath: (local) .MyStruct, (global) log/slog.HandlerOptions
func FindType[T types.Type](pkgPath string, name string) types.Object {
	config := &packages.Config{Mode: packages.NeedTypesInfo, Tests: true}
	pkgs, err := packages.Load(config, pkgPath)
	if err != nil {
		return nil
	}

	islocal := strings.HasPrefix(pkgPath, ".")

	for _, pkg := range pkgs {
		for k, v := range pkg.TypesInfo.Defs {
			if k.Name != name {
				continue
			}
			if v == nil {
				continue
			}
			if !islocal && !v.Exported() {
				continue
			}

			if _, ok := v.Type().Underlying().(T); ok {
				return v
			}
		}
	}

	return nil
}
