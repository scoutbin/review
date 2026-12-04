plain() {
  echo 1
}

branches() {
  local n=0
  if [ "$1" -gt 0 ] && [ "$2" -gt 0 ]; then
    n=1
  elif [ "$1" -lt 0 ] || [ "$2" -lt 0 ]; then
    n=2
  else
    n=3
  fi
  for x in "$@"; do
    if [ "$x" -gt 0 ]; then
      n=$((n + x))
    fi
  done
  for ((i = 0; i < 3; i++)); do
    n=$((n + i))
  done
  while [ "$n" -gt 100 ]; do
    n=$((n - 1))
  done
  until [ "$n" -lt 5 ]; do
    n=$((n - 1))
  done
  echo $((n > 1 ? 1 : 0))
}

cases() {
  case "$1" in
    a) echo a ;;
    b | c) echo bc ;;
    *) echo other ;;
  esac
}

deep() {
  if [ "$1" ]; then
    for x in "$2"; do
      if [ "$3" ]; then
        return 1
      fi
    done
  fi
  return 0
}

logic() {
  if [[ "$1" == a && "$2" == b ]]; then
    echo ok
  fi
}
