# Shared by install.sh and smoke-test.sh; sourced, never run. See docs/deploy.md.
# The variables are read by the scripts that source this file.
# shellcheck shell=sh disable=SC2034

NS=fluyo
# NodePorts from deploy/stalwart/stalwart.yaml; Rancher Desktop forwards them to 127.0.0.1.
HTTP_PORT=31080
HTTPS_PORT=31443
SUBMISSIONS_PORT=31465
IMAPS_PORT=31993
API="http://127.0.0.1:$HTTP_PORT"
# The Fluyo API from deploy/fluyo/fluyo.yaml.
FLUYO_PORT=31880
FLUYO_API="http://127.0.0.1:$FLUYO_PORT"
# Collabora Online from deploy/collabora/collabora.yaml, when documents are on.
DOCUMENTS_PORT=31980

CONTEXT=${FLUYO_CONTEXT:-rancher-desktop}
DOMAIN=${FLUYO_DOMAIN:-fluyo.test}
HOST=${FLUYO_HOSTNAME:-}
# The name browsers and the CLI reach the instance on; HOST stays the mail server's own name.
PUBLIC_HOST=${FLUYO_PUBLIC_HOST:-localhost}
# --drive switches the drive on (deploy/drive/); once its volume exists it stays on.
DRIVE=no
# --documents switches browser editing on (deploy/collabora/), --no-documents off; without either
# it stays as it is.
DOCUMENTS=keep

usage() {
  printf 'usage: sh %s [--context NAME] [--domain DOMAIN] [--hostname HOST] [--public-host HOST] [--drive] [--documents|--no-documents]\n' "$0"
  printf 'defaults: context rancher-desktop, domain fluyo.test, hostname mail.<domain>, public host localhost\n'
  printf -- '--drive: switch the drive on, with its volume fluyo-drive; it stays on once the volume exists\n'
  printf -- '--documents: switch browser editing on (Collabora Online); --no-documents: switch it off; it stays as it is without either\n'
  printf 'env: FLUYO_CONTEXT, FLUYO_DOMAIN, FLUYO_HOSTNAME, FLUYO_PUBLIC_HOST\n'
}

parse_args() {
  while [ $# -gt 0 ]; do
    case $1 in
      --context) CONTEXT=$2; shift 2 ;;
      --domain) DOMAIN=$2; shift 2 ;;
      --hostname) HOST=$2; shift 2 ;;
      --public-host) PUBLIC_HOST=$2; shift 2 ;;
      --drive) DRIVE=yes; shift ;;
      --documents) DOCUMENTS=yes; shift ;;
      --no-documents) DOCUMENTS=no; shift ;;
      -h | --help) usage; exit 0 ;;
      *) printf 'unknown argument: %s\n' "$1" >&2; usage >&2; exit 2 ;;
    esac
  done
  HOST=${HOST:-mail.$DOMAIN}
  PUBLIC_URL="https://$PUBLIC_HOST:$HTTPS_PORT"
}

die() { printf 'error: %s\n' "$*" >&2; exit 1; }

k() { kubectl --context "$CONTEXT" -n "$NS" "$@"; }

# Writes the local CA certificate (ConfigMap fluyo-ca) to $TMP/ca.pem.
load_ca() {
  k get configmap fluyo-ca -o 'jsonpath={.data.ca\.crt}' >"$TMP/ca.pem"
  [ -s "$TMP/ca.pem" ] || die "configmap fluyo-ca has no ca.crt; run deploy/install.sh"
}

# needs_cert PEM: true when the leaf in PEM is missing, has under 30 days left, or misses one of
# the names PUBLIC_HOST, HOST and 127.0.0.1.
needs_cert() {
  [ -s "$1" ] || return 0
  openssl x509 -in "$1" -noout -checkend 2592000 >/dev/null || return 0
  for h in "$PUBLIC_HOST" "$HOST"; do
    openssl x509 -in "$1" -noout -checkhost "$h" | grep -q 'does match' || return 0
  done
  openssl x509 -in "$1" -noout -checkip 127.0.0.1 | grep -q 'does match' || return 0
  return 1
}

# make_cert: writes $TMP/ca.crt and a leaf $TMP/tls.crt, $TMP/tls.key for PUBLIC_HOST, HOST and
# 127.0.0.1. The CA may sign only these names (name constraints) and its key is deleted at once,
# so trusting it trusts this instance and nothing else. 825 days: macOS refuses longer leaves.
make_cert() {
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 826 \
    -keyout "$TMP/ca.key" -out "$TMP/ca.crt" -subj "/CN=Fluyo local CA" \
    -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' -addext 'keyUsage=critical,keyCertSign' \
    -addext "nameConstraints=critical,permitted;DNS:$PUBLIC_HOST,permitted;DNS:$HOST,permitted;DNS:$DOMAIN,permitted;IP:127.0.0.0/255.0.0.0" 2>/dev/null
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
    -keyout "$TMP/tls.key" -out "$TMP/tls.csr" -subj "/CN=$PUBLIC_HOST" 2>/dev/null
  printf 'subjectAltName=DNS:%s,DNS:%s,IP:127.0.0.1\nextendedKeyUsage=serverAuth\nbasicConstraints=critical,CA:FALSE\n' \
    "$PUBLIC_HOST" "$HOST" >"$TMP/tls.ext"
  openssl x509 -req -in "$TMP/tls.csr" -CA "$TMP/ca.crt" -CAkey "$TMP/ca.key" -days 825 \
    -set_serial "0x$(openssl rand -hex 16)" -extfile "$TMP/tls.ext" -out "$TMP/tls.crt" 2>/dev/null
  rm -f "$TMP/ca.key" "$TMP/tls.csr" "$TMP/tls.ext"
}

# Private scratch directory for netrc and password files; removed on exit.
make_tmp() {
  umask 077
  TMP=$(mktemp -d)
  trap 'rm -rf "$TMP"' EXIT
  trap 'exit 130' INT TERM
}

# Creates Secret $1 with key username $2 and a random key password, unless it exists.
ensure_secret() {
  if k get secret "$1" >/dev/null 2>&1; then
    printf 'unchanged: secret/%s\n' "$1"
  else
    openssl rand -hex 24 | tr -d '\n' >"$TMP/new.pw"
    k create secret generic "$1" --from-literal=username="$2" --from-file=password="$TMP/new.pw" >/dev/null
    rm "$TMP/new.pw"
    printf 'created: secret/%s\n' "$1"
  fi
}

# write_netrc NAME USER: writes $TMP/NAME.netrc from the password in $TMP/NAME.pw.
write_netrc() {
  [ -n "$2" ] && [ -s "$TMP/$1.pw" ] || die "secret $1 lacks a user name or password"
  printf 'machine 127.0.0.1 login %s password %s\n' "$2" "$(cat "$TMP/$1.pw")" >"$TMP/$1.netrc"
}

# Reads Secret $1 (keys username, password) into $TMP/$1.pw and $TMP/$1.netrc.
load_secret() {
  k get secret "$1" -o 'jsonpath={.data.password}' | base64 -d >"$TMP/$1.pw"
  write_netrc "$1" "$(k get secret "$1" -o 'jsonpath={.data.username}' | base64 -d)"
}

# logged_in NETRC NAME: true when the server knows the login as NAME or NAME@<domain>.
logged_in() {
  u=$(curl -sS --netrc-file "$1" "$API/jmap/session" 2>/dev/null | jq -r '.username // empty' 2>/dev/null || true)
  [ -n "$u" ] && [ "${u%%@*}" = "$2" ]
}

# jmap NETRC CALLS_JSON: posts one JMAP request (body on stdin, so no secret is in argv),
# fails on a method error or any notCreated/notUpdated/notDestroyed entry.
jmap() {
  out=$(printf '{"using":["urn:ietf:params:jmap:core","urn:ietf:params:jmap:mail","urn:stalwart:jmap"],"methodCalls":%s}' "$2" |
    curl -sS --fail-with-body --netrc-file "$1" -H 'Content-Type: application/json' \
      --data-binary @- "$API/jmap/") || die "JMAP request failed: $out"
  # Report only error types and properties: a validation description may echo a secret.
  errs=$(printf '%s' "$out" | jq -r '.methodResponses[] |
    if .[0] == "error" then "\(.[1].type): \(.[1].description // "")"
    else (.[1] | (.notCreated, .notUpdated, .notDestroyed) // {} | to_entries[] |
      "\(.value.type) \(.value.properties // [] | join(","))") end')
  [ -z "$errs" ] || die "JMAP error: $errs"
  printf '%s' "$out"
}

# Waits for the Fluyo API to roll out and answer /healthz.
wait_fluyo() {
  k rollout status deploy/fluyo --timeout=300s >/dev/null
  i=0
  until curl -fsS -o /dev/null "$FLUYO_API/healthz" 2>/dev/null; do
    i=$((i + 1))
    [ "$i" -lt 30 ] || die "Fluyo API not ready on $FLUYO_API; see: kubectl --context $CONTEXT -n $NS logs deploy/fluyo"
    sleep 2
  done
}

wait_ready() {
  k rollout status deploy/stalwart --timeout=300s >/dev/null
  i=0
  until curl -fsS -o /dev/null "$API/healthz/ready" 2>/dev/null; do
    i=$((i + 1))
    [ "$i" -lt 60 ] || die "Stalwart not ready on $API after rollout; see: kubectl --context $CONTEXT -n $NS logs deploy/stalwart"
    sleep 2
  done
}
