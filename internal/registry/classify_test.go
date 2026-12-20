package registry

import (
	"errors"
	"reflect"
	"strconv"
	"testing"
)

func TestResolve(t *testing.T) {
	tests := []struct {
		ref                   string
		host, api, path, tag  string
		label, short, wantErr string
	}{
		{ref: "nginx:1.25.3", host: "docker.io", api: "https://registry-1.docker.io", path: "library/nginx", tag: "1.25.3", label: "Docker Hub", short: "nginx"},
		{ref: "docker.io/library/nginx:1.25.3", host: "docker.io", api: "https://registry-1.docker.io", path: "library/nginx", tag: "1.25.3", label: "Docker Hub", short: "nginx"},
		{ref: "acme/api:1.3.0", host: "docker.io", api: "https://registry-1.docker.io", path: "acme/api", tag: "1.3.0", label: "Docker Hub", short: "acme/api"},
		{ref: "ghcr.io/o/n:v1", host: "ghcr.io", api: "https://ghcr.io", path: "o/n", tag: "v1", label: "ghcr.io", short: "ghcr.io/o/n"},
		{ref: "quay.io/o/n:3", host: "quay.io", api: "https://quay.io", path: "o/n", tag: "3", label: "quay.io", short: "quay.io/o/n"},
		{ref: "registry.example.com/x:1", wantErr: "unsupported:registry.example.com"},
		{ref: "localhost:5000/x:1", wantErr: "unsupported:localhost:5000"},
		{ref: "nginx", wantErr: "invalid"},
		{ref: "nginx@sha256:" + "a8758716bb6aa4d90071160d27028fe4eaee7ce8166221a97d30440c8eac2be6", wantErr: "invalid"},
		{ref: "", wantErr: "invalid"},
		{ref: "NGINX:1", wantErr: "invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.ref, func(t *testing.T) {
			repo, tag, err := Resolve(tt.ref)
			var ue *UnsupportedError
			switch {
			case tt.wantErr == "invalid":
				if !errors.Is(err, ErrInvalidRef) {
					t.Fatalf("err = %v, want ErrInvalidRef", err)
				}
				return
			case tt.wantErr != "":
				if !errors.As(err, &ue) || "unsupported:"+ue.Host != tt.wantErr {
					t.Fatalf("err = %v, want %s", err, tt.wantErr)
				}
				return
			case err != nil:
				t.Fatal(err)
			}
			if repo.Host != tt.host || repo.API != tt.api || repo.Path != tt.path || tag != tt.tag || repo.Label != tt.label || repo.Short() != tt.short {
				t.Errorf("got %+v tag %q short %q", repo, tag, repo.Short())
			}
		})
	}
}

func TestParseVersion(t *testing.T) {
	ok := map[string]Version{
		"1":                {Parts: []int{1}},
		"1.25":             {Parts: []int{1, 25}},
		"1.25.3":           {Parts: []int{1, 25, 3}},
		"1.2.3.4":          {Parts: []int{1, 2, 3, 4}},
		"v1.2.3":           {V: true, Parts: []int{1, 2, 3}},
		"1.25.3-alpine":    {Parts: []int{1, 25, 3}, Suffix: "alpine"},
		"15.10-alpine3.20": {Parts: []int{15, 10}, Suffix: "alpine3.20"},
		"2024.12.1":        {Parts: []int{2024, 12, 1}},
		"08":               {Parts: []int{8}},
	}
	for tag, want := range ok {
		got, parsed := ParseVersion(tag)
		if !parsed || !reflect.DeepEqual(got, want) {
			t.Errorf("ParseVersion(%q) = %+v, %v; want %+v", tag, got, parsed, want)
		}
	}
	for _, tag := range []string{"latest", "1.2.3.4.5", "18beta1", "1.25.", "-alpine", "1.2-", "99999999999999999999"} {
		if v, parsed := ParseVersion(tag); parsed {
			t.Errorf("ParseVersion(%q) = %+v, want not a version", tag, v)
		}
	}
}

var nginxTags = []string{
	"1.24.0", "1.25.2", "1.25.3", "1.25.4", "1.25.5", "1.26.0", "1.26.1", "1.26.2", "1.26.3",
	"1.27.0", "1.27.1", "1.27.2", "1.27.3", "1.27", "1", "1.25.3-alpine", "1.27.3-alpine",
	"mainline", "latest", "alpine", "stable-perl", "sha256-abc.sig", "18beta1",
}

func TestClassify(t *testing.T) {
	tests := []struct {
		name, current string
		tags          []string
		want          Groups
	}{
		{
			name: "nginx three-part", current: "1.25.3", tags: nginxTags,
			want: Groups{Versioned: true,
				SameMinor:  []string{"1.25.5", "1.25.4"},
				SameMajor:  []string{"1.27.3", "1.27.2", "1.27.1", "1.27.0", "1.26.3", "1.26.2", "1.26.1", "1.26.0"},
				NewerMajor: []string{},
				Other:      []string{"latest", "alpine", "mainline", "stable-perl"}},
		},
		{
			name: "suffix must match exactly", current: "1.25.3-alpine",
			tags: []string{"1.25.4-alpine", "1.25.4", "1.25.4-alpine3.20", "2.0.0-alpine", "1.25.2-alpine"},
			want: Groups{Versioned: true, SameMinor: []string{"1.25.4-alpine"}, SameMajor: []string{}, NewerMajor: []string{"2.0.0-alpine"}, Other: []string{}},
		},
		{
			name: "v prefix must match", current: "v1.2.0",
			tags: []string{"1.3.0", "v1.3.0", "v1.10.0", "v1.9.0", "v2.0.0"},
			want: Groups{Versioned: true, SameMinor: []string{}, SameMajor: []string{"v1.10.0", "v1.9.0", "v1.3.0"}, NewerMajor: []string{"v2.0.0"}, Other: []string{}},
		},
		{
			name: "two parts: no same minor", current: "15.4-alpine",
			tags: []string{"15.5-alpine", "15.10-alpine", "16.0-alpine", "15.10-alpine3.20", "15.10", "15-alpine"},
			want: Groups{Versioned: true, SameMinor: []string{}, SameMajor: []string{"15.10-alpine", "15.5-alpine"}, NewerMajor: []string{"16.0-alpine"}, Other: []string{}},
		},
		{
			name: "one part: newer major only", current: "15",
			tags: []string{"14", "16", "17", "15.4"},
			want: Groups{Versioned: true, SameMinor: []string{}, SameMajor: []string{}, NewerMajor: []string{"17", "16"}, Other: []string{}},
		},
		{
			name: "not a version", current: "stable",
			tags: []string{"latest", "beta", "2024.12.1", "2024.12.0", "2024.12", "2024.11.3-dev", "v2025.1.0", "stable", "dev"},
			want: Groups{SameMinor: []string{}, SameMajor: []string{}, NewerMajor: []string{},
				Versions: []string{"2024.12.1", "2024.12.0", "2024.12"}, Other: []string{"latest", "beta", "dev"}},
		},
		{
			name: "empty", current: "1.0.0", tags: nil,
			want: Groups{Versioned: true, SameMinor: []string{}, SameMajor: []string{}, NewerMajor: []string{}, Other: []string{}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.want.Versions == nil {
				tt.want.Versions = []string{}
			}
			got := Classify(tt.current, tt.tags)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Classify(%q) =\n%+v\nwant\n%+v", tt.current, got, tt.want)
			}
		})
	}
}

func TestClassifyVersionsCapped(t *testing.T) {
	var tags []string
	for i := 0; i < 15; i++ {
		tags = append(tags, "1.0."+strconv.Itoa(i), "1.0."+strconv.Itoa(i)+"rc") // "…rc" isn't a version
	}
	g := Classify("latest", tags)
	if len(g.Versions) != MaxVersions || g.Versions[0] != "1.0.14" || g.Versions[9] != "1.0.5" {
		t.Errorf("Versions = %v", g.Versions)
	}
}
