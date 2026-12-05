package main

import (
	"flag"
	"fmt"
	"os"

	"ezpanel/internal/catalog"
	"ezpanel/internal/localize"
)

func main() {
	dir := flag.String("source", "internal/catalog", "目录源码路径")
	revision := flag.Uint64("revision", 0, "递增发布版本")
	output := flag.String("out", "catalog.json", "签名目录文件")
	indexDir := flag.String("index-dir", "", "发布签名清单及独立 YAML 的目录")
	official := flag.Bool("official", false, "使用官方发布密钥签名")
	check := flag.Bool("check", false, "只校验目录源码")
	flag.Parse()

	if err := run(*dir, *revision, *output, *indexDir, *check, *official); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir string, revision uint64, output, indexDir string, check, official bool) error {
	b, err := catalog.ReadSource(os.DirFS(dir))
	if err != nil {
		return err
	}
	fmt.Printf("目录校验通过：%d 项应用，%d 个镜像源\n", len(b.Apps), len(b.DockerMirrors))
	if check {
		return nil
	}
	b.Revision = revision
	sign, key := catalog.Sign, "EPANEL_CATALOG_PRIVATE_KEY"
	if official {
		sign, key = catalog.SignOfficial, "EPANEL_RELEASE_PRIVATE_KEY"
	}
	data, err := sign(b, os.Getenv(key))
	if err != nil {
		return err
	}
	if err := os.WriteFile(output, data, 0644); err != nil {
		return err
	}
	if indexDir != "" {
		if !official {
			return localize.Error("error.publishing_separate_catalog_files_requires_an_official")
		}
		return catalog.WriteOfficialIndex(b, os.DirFS(dir), indexDir, os.Getenv(key))
	}
	return nil
}
