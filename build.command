#!/bin/bash
set -euo pipefail

cd "$(dirname "$0")"

build_name="build.command"
if [[ "${SNAPOVER_BUILD_DEV:-}" == 1 ]]; then
    build_name="build-dev.command"
fi

if [[ "$(uname -s)" != Darwin ]]; then
    echo "请在 macOS 上运行此脚本，生成 Windows x64、Mac M 系列和 Intel Mac 的包。" >&2
    exit 1
fi

go_bin="$(command -v go || true)"
if [[ -z "$go_bin" ]]; then
    echo "未找到 Go，请安装 go.mod 要求的 Go 版本后重试。" >&2
    exit 1
fi
# The Windows build uses a restricted PATH; keep Go reachable by absolute path.
go_bin="$(cd "$(dirname "$go_bin")" && pwd)/$(basename "$go_bin")"
version="$(/usr/bin/plutil -extract version raw -o - mygo.json)"
# Updates are signed, and a build without the key writes no manifests, so
# installed apps could never update to it. Stop instead.
update_key="$(/usr/bin/plutil -extract updates.privateKey raw -o - mygo.json 2>/dev/null || true)"
update_key="${update_key/#\~/$HOME}"
if [[ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" && ( -z "$update_key" || ! -f "$update_key" ) ]]; then
    echo "缺少更新签名私钥（${update_key:-未配置}），打出来的包不会带更新清单，已停止。" >&2
    echo "先生成一次并备份私钥：go tool mygo keygen -o \"$HOME/.config/snapover/update-keys\"" >&2
    exit 1
fi
# Optional fixed macOS signing identity (self-signed cert CN or SHA-1).
# Keeps the designated requirement anchored to the certificate leaf instead of
# cdhash so Accessibility permissions survive rebuilds and updates.
sign_identity="${SNAPOVER_MACOS_SIGN_IDENTITY:-}"
sign_keychain="${SNAPOVER_MACOS_KEYCHAIN:-}"
sign_keychain="${sign_keychain/#\~/$HOME}"
if [[ -n "$sign_keychain" && ! -f "$sign_keychain" ]]; then
    echo "未找到 macOS 签名钥匙串：$sign_keychain" >&2
    exit 1
fi
if [[ -n "$sign_identity" ]]; then
    security_args=(-p codesigning)
    if [[ -n "$sign_keychain" ]]; then
        security_args+=("$sign_keychain")
    fi
    # Omit -v so self-signed certificates that are not marked Always Trust
    # in Keychain are still detected.
    if ! /usr/bin/security find-identity "${security_args[@]}" 2>/dev/null | \
        SNAPOVER_MATCH_ID="$sign_identity" /usr/bin/awk '
            BEGIN { id = ENVIRON["SNAPOVER_MATCH_ID"] }
            toupper($2) == toupper(id) || index($0, "\"" id "\"") > 0 { found = 1 }
            END { exit !found }
        '; then
        echo "未找到 macOS 代码签名身份：$sign_identity" >&2
        echo "可用 security find-identity -p codesigning${sign_keychain:+ \"$sign_keychain\"} 查看；若钥匙串已锁定，请先解锁。" >&2
        exit 1
    fi
else
    echo "提示：未设置 SNAPOVER_MACOS_SIGN_IDENTITY，macOS 将使用 ad-hoc 签名（重装后需重新授予辅助功能权限）。"
fi
build_tools="$(mktemp -d "${TMPDIR:-/tmp}/snapover-build.XXXXXX")"
trap 'rm -rf "$build_tools"' EXIT
trap 'echo "打包失败，请查看上方错误，处理后重新运行 $build_name。" >&2' ERR

ln -s "$go_bin" "$build_tools/go"

project_dir="$PWD"
out_dir="$PWD/dist"
if [[ "${SNAPOVER_BUILD_DEV:-}" == 1 ]]; then
    out_dir="$PWD/dist/dev"
fi
if [[ "${SNAPOVER_BUILD_DEV:-}" == 1 || -n "$sign_identity" ]]; then
    project_dir="$build_tools/project"
    mkdir -p "$project_dir"
    # MyGo reads mygo.json from the project root; keep the release config intact.
    for path in "$PWD"/*; do
        name="${path##*/}"
        [[ "$name" == mygo.json || "$name" == dist ]] && continue
        ln -s "$path" "$project_dir/$name"
    done
    cp mygo.json "$project_dir/mygo.json"
fi
if [[ "${SNAPOVER_BUILD_DEV:-}" == 1 ]]; then
    /usr/bin/plutil -replace updates.deltas -integer 0 "$project_dir/mygo.json" 2>/dev/null || \
        /usr/bin/plutil -insert updates.deltas -integer 0 "$project_dir/mygo.json"
    echo "本地测试打包：跳过增量更新差集，产物保存在 dist/dev。"
fi
if [[ -n "$sign_identity" ]]; then
    sign_script="$build_tools/sign-macos.sh"
    cat >"$sign_script" <<'EOF'
#!/bin/bash
set -euo pipefail

app="$1"
identity="${SNAPOVER_MACOS_SIGN_IDENTITY:?}"
keychain="${SNAPOVER_MACOS_KEYCHAIN:-}"
keychain="${keychain/#\~/$HOME}"

codesign_args=(--force --timestamp=none --sign "$identity")
if [[ -n "$keychain" ]]; then
    codesign_args+=(--keychain "$keychain")
fi

# mygo skips signNestedCode when macos.signCommand is set; sign nested
# Mach-O binaries (such as snapover-cli) before sealing the outer .app bundle.
resources_dir="$app/Contents/Resources"
if [[ -d "$resources_dir" ]]; then
    while IFS= read -r -d '' file; do
        if /usr/bin/file -b "$file" | grep -q 'Mach-O'; then
            /usr/bin/codesign "${codesign_args[@]}" "$file"
        fi
    done < <(find "$resources_dir" -type f -print0)
fi

/usr/bin/codesign "${codesign_args[@]}" "$app"
/usr/bin/codesign --verify --deep --strict "$app"
EOF
    chmod +x "$sign_script"
    escaped_script="'${sign_script//\'/\'\\\'\'}'"
    # Use macos.signCommand so mygo does not force --timestamp (which fails on
    # self-signed certificates) or --options runtime.
    /usr/bin/plutil -replace macos.signCommand -string "/bin/bash $escaped_script %1" "$project_dir/mygo.json" 2>/dev/null || \
        /usr/bin/plutil -insert macos.signCommand -string "/bin/bash $escaped_script %1" "$project_dir/mygo.json"
    echo "macOS 使用固定证书签名：$sign_identity"
fi

# collect_updates moves the signed update files of a platform out of the
# app's directory, so that the Windows ZIP does not ship them, and keeps
# them together for publishing. Apps update themselves from these files,
# and the app directory should hold only what it runs.
collect_updates() {
    local dir="$1" file
    mkdir -p "$out_dir/releases"
    for file in "$dir"/*.tar.gz "$dir"/*.delta "$dir"/update-*.json \
        "$dir"/install.sh "$dir"/install.ps1; do
        [[ -e "$file" ]] || continue
        mv "$file" "$out_dir/releases/"
    done
}

if [[ ! -f resources/app.png ]]; then
    echo "缺少 resources/app.png" >&2
    exit 1
fi

echo "正在编译命令行入口…"
mkdir -p resources/windows-amd64 resources/darwin-arm64 resources/darwin-amd64
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 "$go_bin" build -trimpath -ldflags="-s -w" \
    -o resources/windows-amd64/snapover-cli.exe ./cmd/snapover-cli
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 "$go_bin" build -trimpath -ldflags="-s -w" \
    -o resources/darwin-arm64/snapover-cli ./cmd/snapover-cli
GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 "$go_bin" build -trimpath -ldflags="-s -w" \
    -o resources/darwin-amd64/snapover-cli ./cmd/snapover-cli

echo "正在打包 Windows 10/11 x64…"
# MyGo always invokes NSIS when found. Exclude Homebrew's crashing
# makensis while retaining MyGo's executable icons, manifest and resources.
PATH="$build_tools:/usr/bin:/bin:/usr/sbin:/sbin" CGO_ENABLED=0 \
    "$go_bin" tool mygo build -platform windows/amd64 -o "$out_dir" "$project_dir"

windows_zip="$out_dir/Snapover-${version}-windows-x64.zip"
# Before the ZIP, so that it holds the app and nothing else.
collect_updates "$out_dir/windows-amd64"
/usr/bin/ditto -c -k --keepParent "$out_dir/windows-amd64" "$build_tools/windows.zip"
mv "$build_tools/windows.zip" "$windows_zip"

echo "正在打包 Mac M 系列（arm64）…"
CGO_ENABLED=0 "$go_bin" tool mygo build -platform darwin/arm64 -o "$out_dir" "$project_dir"
collect_updates "$out_dir/darwin-arm64"

echo "正在打包 Intel Mac（amd64）…"
CGO_ENABLED=0 "$go_bin" tool mygo build -platform darwin/amd64 -o "$out_dir" "$project_dir"
collect_updates "$out_dir/darwin-amd64"

echo "打包完成："
echo "  Windows 10/11 x64：$windows_zip"
echo "  Windows CLI：$out_dir/windows-amd64/snapover-cli.exe"
echo "  Mac 应用：$out_dir/darwin-arm64/Snapover.app"
echo "  Mac CLI：$out_dir/darwin-arm64/Snapover.app/Contents/Resources/snapover-cli"
echo "  Mac 安装包：$out_dir/darwin-arm64/snapover-${version}-arm64.dmg"
echo "  Intel Mac 应用：$out_dir/darwin-amd64/Snapover.app"
echo "  Intel Mac CLI：$out_dir/darwin-amd64/Snapover.app/Contents/Resources/snapover-cli"
echo "  Intel Mac 安装包：$out_dir/darwin-amd64/snapover-${version}-amd64.dmg"
if [[ -n "$sign_identity" ]]; then
    for arch in darwin-arm64 darwin-amd64; do
        dr="$(/usr/bin/codesign -d -r- "$out_dir/$arch/Snapover.app" 2>&1 | sed -n 's/^\(# \)*designated => /designated => /p')"
        echo "  签名要求（${arch}）：$dr"
    done
fi
if [[ "${SNAPOVER_BUILD_DEV:-}" == 1 ]]; then
    echo "  更新包与清单：$out_dir/releases（仅供测试，请勿用于正式发布）"
else
    echo "  更新包与清单：$out_dir/releases（普通上传时最后传 update-*.json）"
fi
