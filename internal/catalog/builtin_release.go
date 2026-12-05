//go:build remote_catalog

package catalog

import "embed"

//go:embed sources/docker-mirrors.yaml
var mirrorDefaults embed.FS

var builtin = func() *Bundle {
	b := &Bundle{Schema: Schema, Official: true}
	if err := readYAML(mirrorDefaults, "sources/docker-mirrors.yaml", &b.DockerMirrors); err != nil {
		panic(err)
	}
	for i, mirror := range b.DockerMirrors {
		normalized, err := NormalizeDockerMirror(mirror)
		if err != nil {
			panic(err)
		}
		b.DockerMirrors[i] = normalized
	}
	return b
}()

func Builtin() *Bundle { return builtin }
