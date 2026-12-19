#!/usr/bin/env bash
# install.sh: first-time setup of Samskipnad's homeserver on heim.
# Run on heim from ~/utplassering/samskipnad/heimtenar, after the
# binaries and this folder (as oppsett/) are copied there; see
# README.md. Safe to run again: it never replaces a key, a secret or
# a config that is already there, so it cannot break a live server.
set -euo pipefail
umask 077

here="$(cd "$(dirname "$0")" && pwd)"
cd "$here/.."

mkdir -p data appservices tailscale

# 32 random bytes as hex, with a letter in front so YAML reads a string.
secret() { printf '%s_%s' "$1" "$(od -An -tx1 -N32 /dev/urandom |
	tr -d ' \n')"; }

if [[ ! -f matrix_key.pem ]]; then
	bin/generate-keys --private-key matrix_key.pem
	echo "made matrix_key.pem (back it up: federation trusts it)"
fi

if [[ ! -f zendrite.yaml ]]; then
	t="$(<"$here/zendrite.yaml.tmpl")"
	printf '%s\n' "${t//@SECRET@/$(secret reg)}" > zendrite.yaml
	echo "made zendrite.yaml"
fi

reg=appservices/samskipnad.yaml
if [[ ! -f $reg ]]; then
	t="$(<"$here/samskipnad-appservice.yaml.tmpl")"
	t="${t//@AS_TOKEN@/$(secret as)}"
	printf '%s\n' "${t//@HS_TOKEN@/$(secret hs)}" > "$reg"
	echo "made $reg"
fi

echo "ready; ~/vakt.sh starts it within five minutes"
