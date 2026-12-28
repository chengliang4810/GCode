# Git for Windows' system profile may create ~/.bash_profile. Read the first
# user startup file directly, letting an existing login profile source .bashrc.
for profile in .bash_profile .bash_login .profile .bashrc; do
  if [[ -r "$HOME/$profile" ]]; then
    source "$HOME/$profile" </dev/null
    break
  fi
done
set +e
{
  printf 'export PATH=%q\n' "$PATH"
  while read -r _ _ name; do
    [[ $name == _[^_]* || $name == rg ]] && continue
    declare -f -- "$name"
  done < <(declare -F)
  shopt -p
  printf 'shopt -s expand_aliases\n'
  for name in "${!BASH_ALIASES[@]}"; do
    [[ $name == rg || ${BASH_ALIASES[$name]} == winpty\ * ]] && continue
    alias -- "$name"
  done
  printf 'set -o pipefail\n'
} >| "$GCODE_SNAPSHOT_FILE"
