//go:build remote_catalog

package catalog

import "embed"

//go:embed sources/docker-mirrors.yaml
var mirrorDefaults embed.FS

var builtin = func() *Bundle {
	b := &Bundle{Schema: Schema}
	if err := readYAML(mirrorDefaults, "sources/docker-mirrors.yaml", &b.DockerMirrors); err != nil {
		panic(err)
	}
	return b
}()

func Builtin() *Bundle { return builtin }
