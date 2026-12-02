#!/bin/bash
set -euo pipefail

script_dir="$(cd "$(dirname "$0")" && pwd -P)"
runtime_root="${COHESION_RUNTIME_ROOT:-}"
runtime_root="${runtime_root#"${runtime_root%%[![:space:]]*}"}"
runtime_root="${runtime_root%"${runtime_root##*[![:space:]]}"}"
pid_file="${runtime_root:-$script_dir}/cohesion.pid"
[[ -f "$pid_file" ]] || { echo "Cohesion has no PID file."; exit 0; }
pid="$(cat "$pid_file")"
if [[ ! "$pid" =~ ^[1-9][0-9]{0,9}$ ]] || (( pid > 2147483647 )); then
  echo "Invalid Cohesion PID file." >&2
  exit 1
fi

is_cohesion() {
  local executable record process_name
  process_name="$(ps -p "$pid" -o comm= 2>/dev/null)" || return 1
  [[ "${process_name##*/}" == *cohesion* ]] || return 1
  if [[ -e "/proc/$pid/exe" ]]; then
    executable="$(readlink "/proc/$pid/exe")" || return 1
    [[ "$executable" -ef "$script_dir/cohesion" ]]
    return
  fi
  # macOS ps may report ./cohesion relative to the application's original cwd.
  # lsof returns the actual executable's vnode path, also for a Finder launch.
  while IFS= read -r record; do
    if [[ "$record" == n* ]]; then
      # Only the main image (first text vnode) identifies the process.
      [[ "${record#n}" -ef "$script_dir/cohesion" ]]
      return
    fi
  done < <(/usr/sbin/lsof -a -p "$pid" -d txt -Fn 2>/dev/null)
  return 1
}

if ! is_cohesion; then
  echo "No matching Cohesion process for this installation."
  exit 0
fi
kill -TERM "$pid"
for _ in {1..20}; do
  if ! is_cohesion; then
    echo "Cohesion stopped."
    exit 0
  fi
  sleep 0.5
done
if is_cohesion; then
  kill -KILL "$pid"
fi
echo "Cohesion stopped."
