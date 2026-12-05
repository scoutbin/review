#!/usr/bin/env bash
# Posts the review brief on a pull request, one comment updated in place.
# Inputs come from the environment, see action.yml.
set -euo pipefail

marker='<!-- scoutbin/review -->'

fail() {
  echo "::error::$*"
  exit 1
}

emit() {
  {
    echo "action=$1"
    echo "comment-id=${2:-}"
  } >>"$GITHUB_OUTPUT"
}

[ "$EVENT_NAME" = pull_request ] ||
  fail "Only the pull_request event is supported, not $EVENT_NAME. pull_request_target gives a write token to a workflow that handles untrusted pull request code."
command -v review >/dev/null ||
  fail "review is not on PATH. Run scoutbin/review before this action."
[[ $BASE_SHA =~ ^[0-9a-f]{40,64}$ && $HEAD_SHA =~ ^[0-9a-f]{40,64}$ ]] ||
  fail "The pull request base and head are not commit ids."
[[ $PR_NUMBER =~ ^[0-9]+$ ]] || fail "The pull request number is not a number."

args=(summary)
[ "$INPUT_ALL" = true ] && args+=(--all)
args+=(--comment --pr-url "$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/pull/$PR_NUMBER" "$BASE_SHA...$HEAD_SHA")

body_file="$(mktemp)"
trap 'rm -f "$body_file"' EXIT

status=0
env -u INPUT_TOKEN review "${args[@]}" >"$body_file" || status=$?
[ "$status" -le 1 ] || exit "$status"
[ "$(head -n 1 "$body_file")" = "$marker" ] ||
  fail "review did not write a comment body."

cat "$body_file" >>"$GITHUB_STEP_SUMMARY"

if [ "$HEAD_REPO" != "$GITHUB_REPOSITORY" ]; then
  echo "::notice::The token is read-only on pull requests from forks. The brief is in the job summary."
  emit skipped
  exit 0
fi

command -v gh >/dev/null || fail "gh is not on PATH."
api="repos/$GITHUB_REPOSITORY/issues"

# The author check keeps a comment that only copies the marker from being edited.
rows="$(GH_TOKEN="$INPUT_TOKEN" gh api --paginate "$api/$PR_NUMBER/comments" \
  --jq '.[] | [.id, .user.login, ((.body // "") | split("\n")[0] | rtrimstr("\r"))] | @tsv')"
id=""
while IFS=$'\t' read -r row_id login first_line; do
  if [ "$login" = "$INPUT_AUTHOR" ] && [ "$first_line" = "$marker" ]; then
    id="$row_id"
    break
  fi
done <<<"$rows"

if [ -z "$id" ]; then
  id="$(GH_TOKEN="$INPUT_TOKEN" gh api -X POST "$api/$PR_NUMBER/comments" -F "body=@$body_file" --jq .id)"
  echo "Created comment $id."
  emit created "$id"
  exit 0
fi

current="$(GH_TOKEN="$INPUT_TOKEN" gh api "$api/comments/$id" --jq .body)"
if [ "${current//$'\r'/}" = "$(cat "$body_file")" ]; then
  echo "Comment $id is up to date."
  emit unchanged "$id"
  exit 0
fi

GH_TOKEN="$INPUT_TOKEN" gh api -X PATCH "$api/comments/$id" -F "body=@$body_file" --jq .id >/dev/null
echo "Updated comment $id."
emit updated "$id"
