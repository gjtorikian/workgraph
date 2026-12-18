#!/bin/sh
# Build offline-installable archives and a formula. No upload or signing.
set -eu
cd "$(dirname "$0")/.."
version=$(go run . --version | awk '{print $NF}')
test -n "$version"
go test ./...
go vet ./...
out="dist/v$version"
mkdir -p "$out"
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
go build -trimpath -o "$stage/workg" .
mkdir -p "$stage/completions"
for shell in bash zsh fish powershell; do
  "$stage/workg" completion "$shell" >"$stage/completions/workg.$shell"
done
cp LICENSE.txt README.md "$stage/"
cp -R docs "$stage/"
for os in darwin linux; do
  for arch in arm64 amd64; do
    CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$stage/workg" .
    COPYFILE_DISABLE=1 tar -C "$stage" -czf "$out/workg-$os-$arch.tar.gz" workg README.md LICENSE.txt completions docs
  done
done
cd "$out"
shasum -a 256 ./*.tar.gz >SHA256SUMS
shasum -a 256 -c SHA256SUMS
{
  cat <<RUBY
class Workg < Formula
  desc "Workgraph operator CLI and terminal monitor for Rex"
  homepage "https://github.com/gjtorikian/workgraph"
  version "$version"
  license "MIT"
RUBY
  for os in darwin linux; do
    if [ "$os" = "darwin" ]; then echo "  on_macos do"; else echo "  on_linux do"; fi
    for arch in arm64 amd64; do
      if [ "$arch" = "arm64" ]; then echo "    on_arm do"; else echo "    on_intel do"; fi
      name="workg-$os-$arch.tar.gz"
      echo "      url \"https://github.com/gjtorikian/workgraph/releases/download/v$version/$name\""
      echo "      sha256 \"$(awk -v n="$name" 'index($2,n){print $1}' SHA256SUMS)\""
      echo "    end"
    done
    echo "  end"
  done
  cat <<'RUBY'
  def install
    bin.install "workg"
    bash_completion.install "completions/workg.bash" => "workg"
    zsh_completion.install "completions/workg.zsh" => "_workg"
    fish_completion.install "completions/workg.fish"
  end

  test do
    assert_match "api-42", shell_output("#{bin}/workg demo --json")
  end
end
RUBY
} >workg.rb
