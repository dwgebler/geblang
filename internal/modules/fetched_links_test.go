package modules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const appWithFetchedAuth = "name: app\nsource: src\ndependencies:\n  auth:\n    git: https://example.invalid/auth.git\n"

func linkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symbolic links are not available:", err)
	}
}

func TestFetchedPackage_ImportThroughALinkOutIsRefused(t *testing.T) {
	const named = "name: auth\nsource: src\npaths: [extra]\ndependencies:\n  inner: {path: lib/inner}\n"
	for _, tc := range []struct{ name, manifest, link, target, importer, module string }{
		{"file beside the importer", named, "src/secret.gb", "outside/secret.gb", "src/totp.gb", "secret"},
		{"dangling file", named, "src/secret.gb", "outside/missing.gb", "src/totp.gb", "secret"},
		{"folder", named, "src/sub", "outside", "src/totp.gb", "sub.secret"},
		{"folder module", named, "src/kit", "outside/kit", "src/totp.gb", "kit"},
		{"init file", named, "src/kit/init.gb", "outside/secret.gb", "src/totp.gb", "kit"},
		{"file beside a nested importer", named, "src/deep/secret.gb", "outside/secret.gb", "src/deep/user.gb", "secret"},
		{"second module root", named, "extra/secret.gb", "outside/secret.gb", "src/totp.gb", "secret"},
		{"file of the application", named, "src/secret.gb", "app/src/own.gb", "src/totp.gb", "secret"},
		{"path dependency inside the package", named, "lib/inner/secret.gb", "outside/secret.gb", "src/totp.gb", "inner.secret"},
		{"test helper", named, "tests/support.gb", "outside/secret.gb", "tests/case_test.gb", "auth.tests.support"},
		{"package without a name", "source: src\n", "src/secret.gb", "outside/secret.gb", "src/totp.gb", "secret"},
		{"package without a manifest", "", "src/secret.gb", "outside/secret.gb", "src/totp.gb", "secret"},
	} {
		// Arrange
		files := map[string]string{
			"app/geblang.yaml": appWithFetchedAuth, "app/src/own.gb": "",
			"outside/secret.gb": "", "outside/kit/init.gb": "",
			"app/vendor/auth/src/totp.gb": "", "app/vendor/auth/src/deep/user.gb": "", "app/vendor/auth/tests/case_test.gb": "",
			"app/vendor/auth/extra/late.gb": "", "app/vendor/auth/lib/inner/geblang.yaml": "name: inner\n",
		}
		if tc.manifest != "" {
			files["app/vendor/auth/geblang.yaml"] = tc.manifest
		}
		root := writeTree(t, files)
		pkg := filepath.Join(root, "app", "vendor", "auth")
		linkOrSkip(t, filepath.Join(root, tc.target), filepath.Join(pkg, tc.link))
		importer := filepath.Join(pkg, tc.importer)
		paths := NestedPaths(importer, []string{filepath.Join(root, "app", "src")})

		// Act
		path, err := NewImportResolver(importer, paths).Resolve(tc.module)

		// Assert
		if err == nil || !strings.Contains(err.Error(), "outside the package") {
			t.Errorf("%s: resolved %q, %v", tc.name, path, err)
		}
	}
}

func TestLinksThatMayBeFollowed_Resolve(t *testing.T) {
	const fetched, plain = "app/vendor/auth/", "libs/auth/"
	for _, tc := range []struct{ name, app, pkg, link, target, module, want string }{
		{"file inside the fetched package", appWithFetchedAuth, fetched, "src/secret.gb", "app/vendor/auth/lib/real.gb", "secret", "src/secret.gb"},
		{"folder inside the fetched package", appWithFetchedAuth, fetched, "src/sub", "app/vendor/auth/lib", "sub.real", "src/sub/real.gb"},
		{"path dependency", "name: app\nsource: src\ndependencies:\n  auth: {path: ../libs/auth}\n", plain, "src/secret.gb", "outside/secret.gb", "secret", "src/secret.gb"},
		{"workspace member", "name: app\nsource: src\ndependencies:\n  auth: {workspace: true}\n", plain, "src/secret.gb", "outside/secret.gb", "secret", "src/secret.gb"},
		{"vendor folder the application does not fetch", "name: app\nsource: src\ndependencies:\n  auth: {path: vendor/auth}\n", fetched, "src/secret.gb", "outside/secret.gb", "secret", "src/secret.gb"},
	} {
		// Arrange
		root := writeTree(t, map[string]string{
			"geblang.yaml": "name: whole\nworkspace:\n  members: [app, libs/auth]\n", "app/geblang.yaml": tc.app, "outside/secret.gb": "",
			"libs/auth/geblang.yaml": "name: auth\nsource: src\n", "app/src/own.gb": "",
			tc.pkg + "geblang.yaml": "name: auth\nsource: src\n", tc.pkg + "src/totp.gb": "", tc.pkg + "lib/real.gb": "",
		})
		linkOrSkip(t, filepath.Join(root, tc.target), filepath.Join(root, tc.pkg, tc.link))
		importer := filepath.Join(root, tc.pkg, "src", "totp.gb")
		paths := NestedPaths(importer, []string{filepath.Join(root, "app", "src")})

		// Act
		path, err := NewImportResolver(importer, paths).Resolve(tc.module)

		// Assert
		if err != nil || path != filepath.Join(root, tc.pkg, tc.want) {
			t.Errorf("%s: resolved %q, %v", tc.name, path, err)
		}
	}
}

func TestFetchedPackageFolderThatIsALink_Resolves(t *testing.T) {
	root := writeTree(t, map[string]string{
		"app/geblang.yaml": appWithFetchedAuth, "work/auth/geblang.yaml": "name: auth\nsource: src\n",
		"work/auth/src/totp.gb": "", "work/auth/src/codec.gb": "",
	})
	linkOrSkip(t, filepath.Join(root, "work", "auth"), filepath.Join(root, "app", "vendor", "auth"))
	folder := filepath.Join(root, "app", "vendor", "auth", "src")

	path, err := NewImportResolver(filepath.Join(folder, "totp.gb"), []string{folder}).Resolve("codec")

	if err != nil || path != filepath.Join(folder, "codec.gb") {
		t.Fatalf("resolved %q, %v", path, err)
	}
}
