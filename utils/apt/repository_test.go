package apt

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var (
	releaseFile = `Origin: ModMyi (Archive)
Label: ModMyi
Suite: stable
Codename: stable
Version: 1.0
Support: http://cydia.saurik.com/support/*
Architectures: iphoneos-arm
Components: main
Description: ModMyi.com - they hosted your apps!
MD5Sum:
 4f03f476fbbfcfc04b7a471bfb6b32e3 15040211 main/binary-iphoneos-arm/Packages
 52e2b38b0ca40710930966579ea81639 1940768 main/binary-iphoneos-arm/Packages.bz2`

	packageFile = `BinaryPackage: me.absidue.ignoexplore
architecture: iphoneos-arm
Version: 0.0.6
Section: Tweaks
Maintainer: absidue
Installed-Size: 88
Depends: firmware (>= 13.0), org.coolstar.libhooker | mobilesubstrate
Filename: ./pool/me.absidue.ignoexplore_0.0.6_iphoneos-arm.deb
Size: 3750
MD5sum: 99b33f7a6b0ff67be3603d1a5cdf57de
SHA1: d0656d068121bd82c81d425ef4af9de9222ebd21
SHA256: d84f3843586229f3f5682a301e23e25a34d9b86e0296ebf99d6ffdddc0c3101f
SHA512: 97cfee4cdd3c7fec1f31a23110bc5c84032f0b6126f353b82ad7da9d97c85c55a588955b38b54b7f8c83f27cd2bf9ede1276161a1c1554a11cfbace7adba9dc5
Homepage: https://github.com/absidue/IGNoExplore/
Description: Hides the explore feed in Instagram and enters search field straight away
 Hides the explore feed on the Instagram search page and focuses the search field immediately.
 .
 Works with the latest Instagram version at the time of release, please file an issue on the GitHub page if it's broken for you.
 .
 No options to configure.
Tag: compatible_min::ios13.0
Name: IGNoExplore
Author: absidue
Icon: https://apt.absidue.me/assets/icons/me.absidue.ignoexplore.png

BinaryPackage: me.absidue.musicrecognitionmoreapps
architecture: iphoneos-arm
Version: 1.0.1
Section: Tweaks
Maintainer: absidue
Installed-Size: 168
Depends: firmware (>= 14.0), mobilesubstrate (>= 0.9.5000)
Filename: ./pool/me.absidue.musicrecognitionmoreapps_1.0.1_iphoneos-arm.deb
Size: 8006
MD5sum: c0b64cea641a9da67ba7de1513d844eb
SHA1: 661811ebc49314e88b414971be3aa9c47d71603d
SHA256: c4a6d899f8a4cb2877bd5a8fa4a8130790dc65c805ff4cbbf9a34a24c1ca628f
SHA512: 6c31b0456cf2e923cd408837a1db61daac927ca5e3387201893de71a7fa5e1ede29a667d9a16fc4b29d28418a4a8748b150511746820d598c28b16c6a74a0134
Homepage: https://github.com/absidue/MusicRecognitionMoreApps/
Description: Open Music Recognition results in more apps
 Open Music Recognition results in more apps.
 Automatically detects which apps you have installed and shows the relevant apps.
 .
 Currently supported apps:
 - YouTube
 - YouTube Music
 - Spotify
 - Deezer
 .
 If your music app is not supported yet, please open an issue or pull request on the GitHub page.
 .
 No options to configure.
Tag: compatible_min::ios14.0
Name: MusicRecognitionMoreApps
Author: absidue

BinaryPackage: me.absidue.musicrecognitionmoreapps
architecture: iphoneos-arm
Version: 1.0
Section: Tweaks
Maintainer: absidue
Installed-Size: 168
Depends: firmware (>= 14.0), mobilesubstrate (>= 0.9.5000)
Filename: ./pool/me.absidue.musicrecognitionmoreapps_1.0_iphoneos-arm.deb
Size: 7088
MD5sum: d7e8d18c16fb947d923969af9f82ba4d
SHA1: 5762101b97655fc7a2313cc75d3f5ebff15c03c3
SHA256: fefc36170b48e391c96a1a8c3aac78d1ab3f95b9eb461408c22be53e039eb570
SHA512: 8d8784919fadf14032889abb6c5e3c933fd561d4da5d6f92c6c24f9ba774f15c0e539df32d0d01a6644c37984b54218a6af05b12361825587c0047ba0df9e12f
Homepage: https://github.com/absidue/MusicRecognitionMoreApps/
Description: Open Music Recognition results in more apps
 Open Music Recognition results in more apps.
 Automatically detects which apps you have installed and shows the relevant apps.
 .
 Currently supported apps:
 - YouTube
 - YouTube Music
 - Spotify
 - Deezer
 .
 If your music app is not supported yet, please open an issue or pull request on the GitHub page.
 .
 No options to configure.
Tag: compatible_min::ios14.0
Name: MusicRecognitionMoreApps
Author: absidue`
)

func TestNewRepository(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "/Packages") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		} else if strings.Contains(r.URL.String(), "/error") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	_, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Errorf("can't create repository: %s", err)
	}

	_, err = NewRepository(context.Background(), "http://192.168.0.%31:8080/", "stable", "")
	if err == nil {
		t.Errorf("error expected but it is nil")
	}

	_, err = NewRepository(context.Background(), svr.URL, "error", "")
	if err == nil {
		t.Errorf("error expected but it is nil")
	}
}

func TestRepository_GetArchitectures(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "/Packages") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		} else if strings.Contains(r.URL.String(), "/error") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Errorf("can't create repository: %s", err)
	}
	if len(repo.GetArchitectures()) != 1 {
		t.Errorf("it should contains only 1 architecture")
	}
}

func TestRepository_GetDistribution(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "/Packages") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Errorf("can't create repository: %s", err)
	}
	if repo.GetDistribution() != "stable" {
		t.Errorf("wrong distribution returned")
	}
}

func TestRepository_GetReleaseURL(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "/Packages") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Errorf("can't create repository: %s", err)
	}
	if repo.GetReleaseURL() != fmt.Sprintf("%s/dists/stable/Release", svr.URL) {
		t.Errorf("wrong distribution returned: %s", repo.GetReleaseURL())
	}
}

func TestRepository_GetRelease(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "/Packages") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Errorf("can't create repository: %s", err)
	}
	if repo.GetRelease() == nil {
		t.Errorf("the release hasn't been parsed")
	}
}

func TestRepository_SetArchitectures(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "/Packages") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Errorf("can't create repository: %s", err)
	}
	if repo.SetArchitecture("iphoneos-arm") != nil {
		t.Errorf("the architecture hasn't been found")
	}
	if repo.SetArchitecture("fake-one") == nil {
		t.Errorf("the function should return nil")
	}
}

func TestRepository_GetPackages(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.String(), "binary-iphoneos-arm/Packages") {
			_, _ = fmt.Fprintf(w, "%s", packageFile)
		} else if strings.HasSuffix(r.URL.String(), "/Packages") {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		} else if strings.HasSuffix(r.URL.String(), "stable/Release") {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		} else {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Errorf("can't create repository: %s", err)
	}
	err = repo.SetArchitecture("iphoneos-arm")
	if err != nil {
		t.Errorf("set architecture: %s", err)
	}
	_, err = repo.GetPackages()
	if err != nil {
		t.Errorf("problem on GetPackages: %s", err)
	}
	packages, err := repo.GetPackages()
	if err != nil {
		t.Errorf("problem on GetPackages: %s", err)
	}
	if len(packages) != 3 {
		t.Errorf("wrong number of packages: %d", len(packages))
	}
}

func TestRepository_GetPackages2(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.String(), "/Packages") {
			_, _ = fmt.Fprintf(w, "%s", packageFile)
		} else if strings.HasSuffix(r.URL.String(), "stable/Release") {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		} else {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Errorf("can't create repository: %s", err)
	}
	if !repo.IsFlat() {
		t.Errorf("it should be a flat repo")
	}
	_, err = repo.GetPackages()
	if err != nil {
		t.Errorf("problem on GetPackages: %s", err)
	}
	packages, err := repo.GetPackages()
	if err != nil {
		t.Errorf("problem on GetPackages: %s", err)
	}
	if len(packages) != 3 {
		t.Errorf("wrong number of packages: %d", len(packages))
	}
}

func TestRepository_ForceIndexURL(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.String(), "/Packages") {
			_, _ = fmt.Fprintf(w, "%s", packageFile)
		} else if strings.HasSuffix(r.URL.String(), "stable/Release") {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		} else {
			w.WriteHeader(404)
			_, _ = w.Write([]byte("not found"))
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Errorf("can't create repository: %s", err)
	}
	if !repo.IsFlat() {
		t.Errorf("it should be a flat repo")
	}
	_, err = repo.GetPackages()
	if err != nil {
		t.Errorf("problem on GetPackages: %s", err)
	}
	packages, err := repo.GetPackages()
	if err != nil {
		t.Errorf("problem on GetPackages: %s", err)
	}
	if len(packages) != 3 {
		t.Errorf("wrong number of packages: %d", len(packages))
	}
}

func TestRepository_GetIndexURL(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.String(), "/Packages.bz2") || strings.HasSuffix(r.URL.String(), "/Packages.gz") {
			w.WriteHeader(404)
		} else if strings.HasSuffix(r.URL.String(), "/Packages") {
			_, _ = fmt.Fprintf(w, "%s", packageFile)
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Fatalf("can't create repository: %s", err)
	}

	// For flat repo, indexURL should be set
	if repo.IsFlat() {
		indexURL := repo.GetIndexURL()
		if indexURL == "" {
			t.Error("GetIndexURL should not be empty for flat repo")
		}
	}
}

func TestRepository_ForceIndexURLMethod(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "/Packages") {
			w.WriteHeader(404)
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Fatalf("can't create repository: %s", err)
	}

	customURL := svr.URL + "/custom/Packages"
	repo.ForceIndexURL(customURL)

	if !repo.IsFlat() {
		t.Error("IsFlat should be true after ForceIndexURL")
	}
	if repo.GetIndexURL() != customURL {
		t.Errorf("GetIndexURL should return forced URL: expected=%s had=%s", customURL, repo.GetIndexURL())
	}
}

func TestRepository_GetIndex(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.String(), "/Packages.bz2") || strings.HasSuffix(r.URL.String(), "/Packages.gz") {
			w.WriteHeader(404)
		} else if strings.HasSuffix(r.URL.String(), "/Packages") {
			_, _ = fmt.Fprintf(w, "%s", packageFile)
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Fatalf("can't create repository: %s", err)
	}

	// Before loading packages, GetIndex should be nil
	if repo.GetIndex() != nil {
		t.Error("GetIndex should be nil before loading packages")
	}

	// Load packages
	_, err = repo.GetPackages()
	if err != nil {
		t.Fatalf("GetPackages failed: %v", err)
	}

	// After loading, GetIndex should not be nil
	if repo.GetIndex() == nil {
		t.Error("GetIndex should not be nil after loading packages")
	}
}

func TestRepository_SetArchitectureNoRelease(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.String(), "/Packages") {
			_, _ = fmt.Fprintf(w, "%s", packageFile)
		} else {
			w.WriteHeader(404)
		}
	}))
	defer svr.Close()

	// Flat repo: SetArchitecture should be no-op
	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Fatalf("can't create flat repository: %s", err)
	}
	if !repo.IsFlat() {
		t.Fatal("expected flat repo")
	}
	err = repo.SetArchitecture("amd64")
	if err != nil {
		t.Errorf("SetArchitecture on flat repo should not error, got: %v", err)
	}
}

func TestRepository_GetArchitecturesNil(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Everything is flat
		if strings.HasSuffix(r.URL.String(), "/Packages") {
			_, _ = fmt.Fprintf(w, "%s", packageFile)
		} else {
			w.WriteHeader(404)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Fatalf("can't create repository: %s", err)
	}

	// Flat repo has no release file, GetArchitectures should return nil
	if repo.GetArchitectures() != nil {
		t.Error("GetArchitectures should return nil when no release file")
	}
}

func TestRepository_ReloadPackages(t *testing.T) {
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.String(), "/Packages.bz2") || strings.HasSuffix(r.URL.String(), "/Packages.gz") {
			w.WriteHeader(404)
		} else if strings.HasSuffix(r.URL.String(), "/Packages") {
			_, _ = fmt.Fprintf(w, "%s", packageFile)
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	repo, err := NewRepository(context.Background(), svr.URL, "stable", "")
	if err != nil {
		t.Fatalf("can't create repository: %s", err)
	}

	err = repo.ReloadPackages()
	if err != nil {
		t.Errorf("ReloadPackages failed: %v", err)
	}
}

func TestRepository_NewRepositoryWithUserAgent(t *testing.T) {
	var gotUA string
	svr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		if strings.Contains(r.URL.String(), "/Packages") {
			w.WriteHeader(404)
		} else {
			_, _ = fmt.Fprintf(w, "%s", releaseFile)
		}
	}))
	defer svr.Close()

	_, err := NewRepository(context.Background(), svr.URL, "stable", "TestAgent/1.0")
	if err != nil {
		t.Fatalf("can't create repository: %s", err)
	}

	if gotUA != "TestAgent/1.0" {
		t.Errorf("wrong user agent: expected=TestAgent/1.0 had=%s", gotUA)
	}
}

// xtBz2Packages is `printf 'Package: xt.bz2pkg\nVersion: 2.0\nArchitecture: amd64\n' | bzip2 -9 | base64`.
const xtBz2Packages = "QlpoOTFBWSZTWZKIjwAAAAjfgAAQQAFVECAAQQA+695QIABIzRoeRB5R6j1NPKeoUAAAAAnkYyBhGK8eJdtIlGjIFpnv1QFe2D4u6t8ZRnUkj4u5IpwoSElER4AA"

type xtAptRoute struct {
	status int
	body   []byte
}

// xtAptServer serves fixed routes; HEAD gets only the status, unknown paths 404.
func xtAptServer(t *testing.T, routes map[string]xtAptRoute) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rt, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(rt.status)
		if r.Method != http.MethodHead {
			w.Write(rt.body)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func xtGzip(t *testing.T, s string) []byte {
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	zw.Write([]byte(s))
	zw.Close()
	return b.Bytes()
}

func xtBz2(t *testing.T) []byte {
	b, err := base64.StdEncoding.DecodeString(xtBz2Packages)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRepository_FlatCompressedIndexes(t *testing.T) {
	cases := []struct {
		name, path string
		body       []byte
		want       int
		wantType   string
	}{
		{"gz", "/Packages.gz", xtGzip(t, packageFile), 3, "gz"},
		{"bz2", "/Packages.bz2", xtBz2(t), 1, "bz2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := xtAptServer(t, map[string]xtAptRoute{tc.path: {200, tc.body}})
			repo, err := NewRepository(context.Background(), srv.URL, "stable", "")
			if err != nil {
				t.Fatalf("NewRepository: %s", err)
			}
			if !repo.IsFlat() || repo.GetIndexURL() != srv.URL+tc.path {
				t.Fatalf("flat=%v index=%s", repo.IsFlat(), repo.GetIndexURL())
			}
			// SetArchitecture is a no-op on flat repos.
			if err := repo.SetArchitecture("whatever"); err != nil {
				t.Fatalf("SetArchitecture on flat repo: %s", err)
			}
			pkgs, err := repo.GetPackages()
			if err != nil {
				t.Fatalf("GetPackages: %s", err)
			}
			if len(pkgs) != tc.want || repo.GetIndex().Type != tc.wantType {
				t.Fatalf("got %d packages type %q", len(pkgs), repo.GetIndex().Type)
			}
			if tc.name == "bz2" && (pkgs[0].Package != "xt.bz2pkg" || pkgs[0].Version != "2.0") {
				t.Fatalf("unexpected package: %+v", pkgs[0])
			}
			// findRelease refuses flat repositories.
			if err := repo.findRelease(); err == nil {
				t.Fatalf("findRelease on flat repo should fail")
			}
		})
	}
}

func TestRepository_FlatIndexErrors(t *testing.T) {
	// HEAD succeeds but GET fails.
	srv := xtAptServer(t, map[string]xtAptRoute{"/Packages": {200, nil}})
	repo, _ := NewRepository(context.Background(), srv.URL, "", "")
	srv.Close()
	if _, err := repo.GetPackages(); err == nil || !strings.Contains(err.Error(), "can't download index file") {
		t.Fatalf("expected download error, got %v", err)
	}

	// Invalid gzip.
	srv = xtAptServer(t, map[string]xtAptRoute{"/Packages.gz": {200, []byte("not gzip")}})
	repo, _ = NewRepository(context.Background(), srv.URL, "", "")
	if err := repo.ReloadPackages(); err == nil || !strings.Contains(err.Error(), "can't parse the index") {
		t.Fatalf("expected parse error, got %v", err)
	}
	if repo.GetIndex() != nil {
		t.Fatalf("index must stay nil on parse error")
	}
}

func TestRepository_ReleaseErrors(t *testing.T) {
	// Server unreachable: every HEAD fails.
	srv := xtAptServer(t, nil)
	url := srv.URL
	srv.Close()
	if _, err := NewRepository(context.Background(), url, "stable", ""); err == nil || !strings.Contains(err.Error(), "cannot get") {
		t.Fatalf("expected connection error, got %v", err)
	}

	// Release missing.
	srv = xtAptServer(t, nil)
	if _, err := NewRepository(context.Background(), srv.URL, "stable", ""); err == nil || !strings.Contains(err.Error(), "release file not found") {
		t.Fatalf("expected release not found, got %v", err)
	}

	// HEAD 200 but GET answers with a different status: download error.
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dists/stable/Release" && r.Method == http.MethodHead {
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	if _, err := NewRepository(context.Background(), srv.URL, "stable", ""); err == nil || !strings.Contains(err.Error(), "cannot download") {
		t.Fatalf("expected download error, got %v", err)
	}

	// Malformed Release.
	srv2 := xtAptServer(t, map[string]xtAptRoute{"/dists/stable/Release": {200, []byte(" continuation without field\n")}})
	if _, err := NewRepository(context.Background(), srv2.URL, "stable", ""); err == nil || !strings.Contains(err.Error(), "cannot parse") {
		t.Fatalf("expected parse error, got %v", err)
	}
}

func TestRepository_FindIndexPreconditions(t *testing.T) {
	notFlat := false
	r := &Repository{isFlat: &notFlat, context: context.Background()}
	if err := r.findIndex(); err == nil || err.Error() != "release file not parsed" {
		t.Fatalf("got %v", err)
	}
	if _, err := r.GetPackages(); err == nil || !strings.Contains(err.Error(), "retrieving index") {
		t.Fatalf("GetPackages: got %v", err)
	}
	if err := r.SetArchitecture("amd64"); err == nil {
		t.Fatalf("SetArchitecture without release should fail")
	}
	r.releaseFile = &Release{Architectures: []string{"amd64"}}
	if err := r.findIndex(); err == nil || err.Error() != "need to set the architecture" {
		t.Fatalf("got %v", err)
	}
}

func xtReleaseFor(paths ...string) []byte {
	var b strings.Builder
	b.WriteString("Suite: stable\nArchitectures: amd64 arm64\nComponents: main\nMD5Sum:\n")
	for _, p := range paths {
		fmt.Fprintf(&b, " 00000000000000000000000000000000 1 %s\n", p)
	}
	return []byte(b.String())
}

func TestRepository_DistIndexes(t *testing.T) {
	cases := []struct {
		name    string
		routes  map[string]xtAptRoute
		release []string
		want    int
		wantErr string
		wantURL string
	}{
		{
			name:    "gz",
			release: []string{"main/binary-amd64/Packages.gz"},
			routes:  map[string]xtAptRoute{"/dists/stable/main/binary-amd64/Packages.gz": {200, xtGzip(t, packageFile)}},
			want:    3, wantURL: "/dists/stable/main/binary-amd64/Packages.gz",
		},
		{
			name:    "bz2",
			release: []string{"main/binary-amd64/Packages.bz2"},
			routes:  map[string]xtAptRoute{"/dists/stable/main/binary-amd64/Packages.bz2": {200, xtBz2(t)}},
			want:    1, wantURL: "/dists/stable/main/binary-amd64/Packages.bz2",
		},
		{
			name:    "bad gz",
			release: []string{"main/binary-amd64/Packages.gz"},
			routes:  map[string]xtAptRoute{"/dists/stable/main/binary-amd64/Packages.gz": {200, []byte("garbage")}},
			wantErr: "can't parse the index",
		},
		{
			name:    "listed but not downloadable",
			release: []string{"main/binary-amd64/Packages", "main/binary-arm64/Packages"},
			routes:  map[string]xtAptRoute{"/dists/stable/main/binary-arm64/Packages": {200, []byte(packageFile)}},
			wantErr: "can't find package indexes",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.routes["/dists/stable/Release"] = xtAptRoute{200, xtReleaseFor(tc.release...)}
			srv := xtAptServer(t, tc.routes)
			repo, err := NewRepository(context.Background(), srv.URL, "stable", "xt-agent")
			if err != nil {
				t.Fatalf("NewRepository: %s", err)
			}
			if err := repo.SetArchitecture("amd64"); err != nil {
				t.Fatalf("SetArchitecture: %s", err)
			}
			pkgs, err := repo.GetPackages()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected %q, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil || len(pkgs) != tc.want || repo.GetIndexURL() != srv.URL+tc.wantURL {
				t.Fatalf("got %d pkgs, err %v, url %s", len(pkgs), err, repo.GetIndexURL())
			}
			// Switching architecture resets the parsed index.
			if err := repo.SetArchitecture("arm64"); err != nil || repo.GetIndex() != nil {
				t.Fatalf("SetArchitecture(arm64): err=%v index=%v", err, repo.GetIndex())
			}
		})
	}
}

func TestRepository_RequestBuildErrors(t *testing.T) {
	r := &Repository{context: context.Background()}
	if err := r.getFileTo("http://bad host/\x7f", io.Discard); err == nil {
		t.Errorf("getFileTo should fail on an invalid URL")
	}
	if code, err := r.headRequest("http://bad host/\x7f"); err == nil || code != -1 {
		t.Errorf("headRequest should fail on an invalid URL, got (%d,%v)", code, err)
	}
}
