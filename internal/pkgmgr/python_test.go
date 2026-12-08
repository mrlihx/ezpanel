package pkgmgr

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestRuntimeEnvironmentsReadWriteAndDuplicateVersions(t *testing.T) {
	for _, id := range []string{"python", "go", "nodejs"} {
		t.Run(id, func(t *testing.T) {
			dir := t.TempDir()
			got, err := readRuntimeEnvironments(dir)
			if err != nil || len(got) != 0 {
				t.Fatalf("empty dir items = %v, error = %v", got, err)
			}
			items := []RuntimeEnvironment{
				{ID: "first", Version: "3.12", Image: "sha256:img1"},
				{ID: "second", Version: "3.12", Image: "sha256:img1"},
			}
			if err := writeRuntimeEnvironments(dir, items); err != nil {
				t.Fatal(err)
			}
			got, err = readRuntimeEnvironments(dir)
			if err != nil || !slices.Equal(items, got) {
				t.Fatalf("stored items = %v, error = %v", got, err)
			}
			if err := writeRuntimeEnvironments(dir, []RuntimeEnvironment{}); err != nil {
				t.Fatal(err)
			}
			got, err = readRuntimeEnvironments(dir)
			if err != nil || len(got) != 0 {
				t.Fatalf("cleared items = %v, error = %v", got, err)
			}
		})
	}
}

func TestNewerContainerReleasePostgres(t *testing.T) {
	if !newerContainerRelease("postgresql", "18.8", "18.7") {
		t.Fatal("expected postgresql 18.8 to be newer than 18.7")
	}
	if newerContainerRelease("postgresql", "18.7", "18.7") {
		t.Fatal("expected equal postgresql versions not to be newer")
	}
	if newerContainerRelease("postgresql", "18.0", "17.9") {
		t.Fatal("expected cross-major postgresql version not to be treated as patch upgrade")
	}
	if !newerContainerRelease("postgresql", "9.6.24", "9.6.23") {
		t.Fatal("expected postgresql 9.6.24 to be newer than 9.6.23")
	}
}

func TestJavaAndTomcatUpdateDetection(t *testing.T) {
	m := New()
	m.sourceCache = map[string]versionCache{
		"java:" + containerCatalogSource: {
			SyncedAt: time.Now(),
			List: []Release{
				{Version: "21.0.14+7", URL: "eclipse-temurin:21.0.14_7-jdk-noble", Source: "Docker Hub", Method: "docker"},
				{Version: "8u522-b01", URL: "eclipse-temurin:8u522-b01-jdk-noble", Source: "Docker Hub", Method: "docker"},
			},
		},
		"tomcat:" + containerCatalogSource: {
			SyncedAt: time.Now(),
			List: []Release{
				{Version: "11.0.30", URL: "tomcat:11.0.30-jre21-temurin", Source: "Docker Hub", Method: "docker"},
				{Version: "10.1.63", URL: "tomcat:10.1.63-jre21-temurin", Source: "Docker Hub", Method: "docker"},
			},
		},
	}

	ctx := context.Background()
	if got := m.ContainerUpdateVersion(ctx, "java", "21.0.13.1+2"); got != "21.0.14+7" {
		t.Fatalf("java 21 update = %q, want 21.0.14+7", got)
	}
	if got := m.ContainerUpdateVersion(ctx, "java", "8u514-b01"); got != "8u522-b01" {
		t.Fatalf("java 8 update = %q, want 8u522-b01", got)
	}
	if got := m.ContainerUpdateVersion(ctx, "java", "21.0.14+7"); got != "" {
		t.Fatalf("java up-to-date returned %q, want empty", got)
	}
	if got := m.ContainerUpdateVersion(ctx, "tomcat", "11.0.29"); got != "11.0.30" {
		t.Fatalf("tomcat 11 update = %q, want 11.0.30", got)
	}
	if got := m.ContainerUpdateVersion(ctx, "tomcat", "10.1.62"); got != "10.1.63" {
		t.Fatalf("tomcat 10 update = %q, want 10.1.63", got)
	}
}
