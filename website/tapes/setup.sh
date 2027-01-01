# Sourced, hidden, at the start of every tape (make gifs runs each tape in
# the pinned VHS image with --network none). It builds a throwaway demo
# repository and a creep config that uses the stub model, a local program
# that answers from fixed rules (internal/tools/stubmodel). No key, no
# network, no path or file from the machine that records.
#
# Usage: source tapes/setup.sh [install]
#   install  leave creep off PATH, for the tape that installs it.

export HOME=/home/demo
# The image sets no locale; most terminals are UTF-8, and creep reads the
# locale to choose between its Unicode and its ASCII progress line.
export LC_ALL=C.UTF-8
export PS1='\[\e[1;36m\]\W\[\e[0m\] $ '
mkdir -p "$HOME/.creep" "$HOME/shop" "$HOME/.local/bin"
export PATH="$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin"
if [ "${1:-}" != install ]; then
	export PATH="/opt/creep:$PATH"
fi

cat >"$HOME/.creep/config.yaml" <<'EOF'
# Recording only: a stub model, a local program that answers from fixed
# rules. On your machine use a preset such as `model: { preset: claude-code }`.
model:
  contract: command
  run: /opt/creep/stubmodel
EOF

cp /vhs/tapes/demo/app.py "$HOME/shop/app.py"
cp /vhs/tapes/demo/mcp.json /vhs/tapes/demo/mcp-requests.jsonl "$HOME/"
# An empty repository, made by hand because the image has no git: outside one
# creep warns that it expects a repository root.
mkdir -p "$HOME/shop/.git/objects" "$HOME/shop/.git/refs"
echo "ref: refs/heads/main" >"$HOME/shop/.git/HEAD"
mkdir -p "$HOME/shop/.github/workflows"
cp /vhs/tapes/demo/creep.yml "$HOME/shop/.github/workflows/creep.yml"

# The install tape downloads nothing: it packs the creep under test the way
# a release archive holds it, with a checksums.txt beside it.
if [ "${1:-}" = install ]; then
	version="$(/opt/creep/creep version | sed -n '1s/^creep v//p')"
	arch="$(dpkg --print-architecture)"
	mkdir -p "$HOME/Downloads"
	tar -czf "$HOME/Downloads/creep_${version}_linux_${arch}.tar.gz" -C /opt/creep creep
	(cd "$HOME/Downloads" && sha256sum creep_*.tar.gz >checksums.txt)
fi
cd "$HOME/shop" || return 1
