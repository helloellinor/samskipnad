# ---- samskipnad-heimtenar ----
# Samskipnad sin eigen Matrix-tenar og den nye sida, ute paa
# https://samskipnad.tail3b07b9.ts.net gjenom ein eigen Tailscale-node
# (samskipnad) med eigen Funnel. Kjelda er deploy/heim i
# samskipnad-repoet paa Mac-en; sjaa README.md der.
#   noden   tailscaled i heimtenar/tailscale     (tmux: sk-tailscale)
#   matrix  Zendrite paa 8103                    (tmux: sk-zendrite)
#   nett    Samskipnad paa 8104, spegla til 8103 (tmux: sk-nett)
# Oekt-namni byrjar ikkje paa "samskipnad": `kill-session -t samskipnad`
# i blokki ovanfor kunde elles treffa dei. "=" gjer namnet eksakt.
SKD="$HOME/utplassering/samskipnad"
SKH="$SKD/heimtenar"
SKN="$SKD/nett"
SKSOCK="$SKH/tailscale/tailscaled.sock"
SKTS=("$SKH/bin/tailscale" "--socket=$SKSOCK")
SKURL="https://samskipnad.tail3b07b9.ts.net"
if "${SKTS[@]}" version --daemon >/dev/null 2>&1; then
    logg "samskipnad-noden svarar"
else
    logg "samskipnad-noden svarar ikkje — reiser honom"
    SKCMD="bin/tailscaled --tun=userspace-networking --socket=$SKSOCK"
    SKCMD+=" --statedir=$SKH/tailscale --port=0"
    SKCMD+=" >> $SKH/tailscale/tailscaled.logg 2>&1"
    gjer tmux kill-session -t =sk-tailscale
    gjer tmux new-session -d -s sk-tailscale -c "$SKH" "$SKCMD"
fi
if [[ -f "$SKH/zendrite.yaml" ]]; then
    if svarar "http://127.0.0.1:8103/_matrix/client/versions"; then
        logg "samskipnad-matrix svarar"
    else
        logg "samskipnad-matrix svarar ikkje — reiser honom"
        SKCMD="bin/zendrite -config zendrite.yaml"
        SKCMD+=" -http-bind-address 127.0.0.1:8103 >> zendrite.logg 2>&1"
        gjer tmux kill-session -t =sk-zendrite
        gjer tmux new-session -d -s sk-zendrite -c "$SKH" "$SKCMD"
    fi
fi
if [[ -x "$SKN/samskipnad" ]]; then
    if svarar "http://127.0.0.1:8104/"; then
        logg "samskipnad-nett svarar"
    else
        logg "samskipnad-nett svarar ikkje — reiser honom"
        SKCMD="./samskipnad -addr 127.0.0.1:8104 -log grupper.jsonl"
        SKCMD+=" -style $SKD/stil -origin $SKURL"
        SKCMD+=" -matrix http://127.0.0.1:8103"
        SKCMD+=" -matrix-registration $SKH/appservices/samskipnad.yaml"
        SKCMD+=" -matrix-server samskipnad.tail3b07b9.ts.net"
        SKCMD+=" >> samskipnad.logg 2>&1"
        gjer tmux kill-session -t =sk-nett
        gjer tmux new-session -d -s sk-nett -c "$SKN" "$SKCMD"
    fi
fi
# Funnel: / til sida, /_matrix og /.well-known/matrix til Zendrite.
# Oppsettet ligg i tilstanden til noden og overlever umstarting; det
# vert lagt paa att berre naar noden er innlogga og adressa ikkje svarar.
SKST="$("${SKTS[@]}" status --json 2>/dev/null)"
if svarar "$SKURL/_matrix/client/versions"; then
    logg "samskipnad-funnel svarar ($SKURL)"
elif grep -q '"BackendState": *"Running"' <<< "$SKST"; then
    logg "samskipnad-funnel svarar ikkje — legg Funnel paa att"
    SKZ="http://127.0.0.1:8103"
    gjer "${SKTS[@]}" funnel --bg --https=443 http://127.0.0.1:8104
    gjer "${SKTS[@]}" funnel --bg --https=443 --set-path=/_matrix \
        "$SKZ/_matrix"
    gjer "${SKTS[@]}" funnel --bg --https=443 \
        --set-path=/.well-known/matrix "$SKZ/.well-known/matrix"
else
    SKLOGIN="$(grep -o 'https://login[^"]*' <<< "$SKST")"
    logg "samskipnad-noden er ikkje innlogga: ${SKLOGIN:-ingen lenkje}"
fi
