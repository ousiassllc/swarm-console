package safety

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/ousiassllc/swarm-console/internal/apperr"
)

// maxPluginManifestBytes は plugin.json の読む上限。
const maxPluginManifestBytes = 64 << 10

// pluginNameRE は plugin.json の name に許す形（スキルの呼び出し /<name>:<skill> の 1 行目に入るので、英数字・. _ - だけ）。
var pluginNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// CheckPluginDir は dispatch_task の plugin_dir を検証し、シンボリックリンク解決後の絶対パスと、
// <dir>/.claude-plugin/plugin.json の name を返す（Issue #203）。
// 空・相対・制御文字・"'"（--plugin-dir にはシェルが読む '…' で渡す）・存在しない・ディレクトリでない・plugin_dir_roots の外・
// denied_paths の配下・plugin.json が無い（一般ファイルでない）・読めない・name が無い／不正は、どれも invalid_args（field=plugin_dir）。
// 根の外かどうかを理由で出し分けない（フォルダの有無を漏らさない）。
func (p *Policy) CheckPluginDir(path string) (dir, name string, err error) {
	bad := apperr.New(apperr.InvalidArgs, "field", "plugin_dir")
	if checkPathSyntax("plugin_dir", path, true) != nil {
		return "", "", bad
	}
	resolved, rerr := filepath.EvalSymlinks(path)
	if rerr != nil {
		return "", "", bad
	}
	resolved = filepath.Clean(resolved)
	if !isDir(resolved) || underAny(resolved, p.deniedPaths) || !underAny(resolved, p.pluginRoots) {
		return "", "", bad
	}
	name, ok := readPluginName(filepath.Join(resolved, ".claude-plugin", "plugin.json"))
	if !ok {
		return "", "", bad
	}
	return resolved, name, nil
}

// readPluginName は plugin.json の name を返す。一般ファイル（リンク不可）でない・大きすぎる・JSON でない・name が不正なら ok は false。
func readPluginName(manifest string) (string, bool) {
	info, err := os.Lstat(manifest)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	f, err := os.Open(manifest) //nolint:gosec // 検証済みの plugin_dir の下の固定の名前
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxPluginManifestBytes+1))
	if err != nil || len(data) > maxPluginManifestBytes {
		return "", false
	}
	var m struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(data, &m) != nil || !pluginNameRE.MatchString(m.Name) {
		return "", false
	}
	return m.Name, true
}
