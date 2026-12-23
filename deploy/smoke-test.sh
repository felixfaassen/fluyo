#!/bin/sh
# Proves a local Fluyo instance works: SMTP in, IMAP and JMAP out, OIDC discovery, the Fluyo API,
# and Collabora Online when documents are on.
# Prints one line per check; exits 0 only when every check passes. Runbook: docs/deploy.md.
set -eu
# shellcheck source=deploy/common.sh
. "$(dirname "$0")/common.sh"
parse_args "$@"
make_tmp

fails=0
check() { # check NAME COMMAND...: runs COMMAND quietly and prints OK or FAIL for NAME
  name=$1
  shift
  # A subshell, so a die inside a check fails that check only.
  if ("$@") >"$TMP/out" 2>&1; then
    printf 'OK    %s\n' "$name"
  else
    printf 'FAIL  %s: %s\n' "$name" "$(tail -n 3 "$TMP/out" | tr '\n' ' ')"
    fails=$((fails + 1))
  fi
}

# Test account `smoke`, password in Secret stalwart-smoke; created on the first run, reused after.
load_secret stalwart-admin
ensure_secret stalwart-smoke smoke >/dev/null
load_secret stalwart-smoke
if ! logged_in "$TMP/stalwart-smoke.netrc" smoke; then
  ids=$(jmap "$TMP/stalwart-admin.netrc" "$(jq -nc --arg d "$DOMAIN" \
    '[["x:Domain/get",{"properties":["name"]},"0"],["x:Account/get",{"properties":["name"]},"1"]]')")
  domain_id=$(printf '%s' "$ids" | jq -r --arg d "$DOMAIN" '.methodResponses[0][1].list[] | select(.name == $d) | .id')
  smoke_id=$(printf '%s' "$ids" | jq -r '.methodResponses[1][1].list[] | select(.name == "smoke") | .id')
  [ -n "$domain_id" ] || die "domain $DOMAIN not found; run deploy/install.sh first"
  if [ -z "$smoke_id" ]; then
    jmap "$TMP/stalwart-admin.netrc" "$(jq -nc --arg d "$domain_id" --rawfile pw "$TMP/stalwart-smoke.pw" \
      '[["x:Account/set",{"create":{"s":{"@type":"User","name":"smoke","domainId":$d,"roles":{"@type":"User"},
        "credentials":{"0":{"@type":"Password","secret":$pw}}}}},"0"]]')" >/dev/null
  else
    jmap "$TMP/stalwart-admin.netrc" "$(jq -nc --arg id "$smoke_id" --rawfile pw "$TMP/stalwart-smoke.pw" \
      '[["x:Account/set",{"update":{($id):{"credentials":{"0":{"@type":"Password","secret":$pw}}}}},"0"]]')" >/dev/null
  fi
fi
check "account smoke@$DOMAIN logs in over JMAP" logged_in "$TMP/stalwart-smoke.netrc" smoke

# A unique subject per run, so an older message cannot pass the checks.
token="fluyo-smoke-$(date +%s)-$$"
addr="smoke@$DOMAIN"
printf 'From: %s\r\nTo: %s\r\nSubject: %s\r\n\r\nSmoke test.\r\n' "$addr" "$addr" "$token" >"$TMP/msg.eml"

# Every TLS check trusts only the instance's own CA, so it also proves the certificate.
load_ca
check "SMTP submission on port $SUBMISSIONS_PORT" curl -sS --cacert "$TMP/ca.pem" --netrc-file "$TMP/stalwart-smoke.netrc" \
  --mail-from "$addr" --mail-rcpt "$addr" -T "$TMP/msg.eml" "smtps://127.0.0.1:$SUBMISSIONS_PORT"

# Delivery is asynchronous: poll IMAP for up to 30 seconds.
imap_has_mail() {
  i=0
  while [ "$i" -lt 15 ]; do
    curl -sS --cacert "$TMP/ca.pem" --netrc-file "$TMP/stalwart-smoke.netrc" "imaps://127.0.0.1:$IMAPS_PORT/INBOX" \
      -X "SEARCH SUBJECT \"$token\"" | grep -qE '^\* SEARCH [0-9]' && return 0
    i=$((i + 1))
    sleep 2
  done
  echo "no message with subject $token in INBOX"
  return 1
}
check "IMAP on port $IMAPS_PORT reads the message" imap_has_mail

jmap_has_mail() {
  acct=$(curl -sS --netrc-file "$TMP/stalwart-smoke.netrc" "$API/jmap/session" |
    jq -r '.primaryAccounts["urn:ietf:params:jmap:mail"]')
  jmap "$TMP/stalwart-smoke.netrc" "$(jq -nc --arg a "$acct" --arg t "$token" \
    '[["Email/query",{"accountId":$a,"filter":{"subject":$t}},"0"]]')" |
    jq -e '.methodResponses[0][1].ids | length > 0'
}
check "JMAP finds the message" jmap_has_mail

# The issuer must be the public URL, which proves STALWART_PUBLIC_URL reached the server.
oidc_ok() {
  curl -sS --cacert "$TMP/ca.pem" --connect-to "$PUBLIC_HOST:$HTTPS_PORT:127.0.0.1:$HTTPS_PORT" "$PUBLIC_URL/.well-known/openid-configuration" |
    jq -e --arg u "$PUBLIC_URL" '(.issuer | rtrimstr("/")) == $u and (.jwks_uri | startswith($u))'
}
check "OIDC discovery at $PUBLIC_URL" oidc_ok

# The API answers: healthy, serves its spec, and refuses a request without a token.
api_ok() {
  curl -fsS "$FLUYO_API/healthz" &&
    curl -fsS "$FLUYO_API/api/v1/openapi.json" | jq -e '.paths["/api/v1/audit"]' >/dev/null &&
    [ "$(curl -sS -o /dev/null -w '%{http_code}' "$FLUYO_API/api/v1/audit")" = 401 ]
}
check "Fluyo API on port $FLUYO_PORT" api_ok

# Browser editing, when on (deploy/collabora/): Collabora's WOPI discovery offers Word files.
documents_ok() {
  curl -fsS "http://127.0.0.1:$DOCUMENTS_PORT/hosting/discovery" | grep -q 'ext="docx"'
}
# A failed lookup is a check of its own, so the summary still prints.
if editor=$(k get deploy collabora --ignore-not-found -o 'jsonpath={.metadata.name}' 2>"$TMP/editor.err"); then
  [ -z "$editor" ] || check "Collabora on port $DOCUMENTS_PORT" documents_ok
else
  check "deployment collabora readable" sh -c 'cat "$1"; exit 1' sh "$TMP/editor.err"
fi

[ "$fails" -eq 0 ] || { printf '%s check(s) failed\n' "$fails"; exit 1; }
printf 'all checks passed\n'
