#!/usr/bin/env bash
# install.sh: first-time setup of Samskipnad's homeserver on heim.
# Run on heim from ~/utplassering/samskipnad/heimtenar, after the
# binaries and this folder (as oppsett/) are copied there; see
# README.md. Safe to run again: it never replaces a key, a secret or
# zendrite.yaml. Only the app service registration is written again
# from its template, with the tokens it already has.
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

# The registration is the template plus this server's two tokens. The
# tokens are made once and kept; the rest (the namespace above all)
# comes from the template on every run, so it cannot drift from the
# repo. A changed file is kept as .foer-<time> beside it.
reg=appservices/samskipnad.yaml
token() { [[ ! -f $reg ]] || sed -n "s/^$1: *//p" "$reg"; }
as="$(token as_token)"
hs="$(token hs_token)"
t="$(<"$here/samskipnad-appservice.yaml.tmpl")"
t="${t//@AS_TOKEN@/${as:-$(secret as)}}"
printf '%s\n' "${t//@HS_TOKEN@/${hs:-$(secret hs)}}" > "$reg.ny"
if [[ -f $reg ]] && cmp -s "$reg" "$reg.ny"; then
	rm "$reg.ny"
else
	if [[ -f $reg ]]; then
		cp -a "$reg" "$reg.foer-$(date +%Y%m%d-%H%M%S)"
	fi
	mv "$reg.ny" "$reg"
	echo "wrote $reg: restart Zendrite, then the app"
fi

echo "ready; ~/vakt.sh starts it within five minutes"
