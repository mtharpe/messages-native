#!/usr/bin/env bash
# Validate three raw synthetic workload rows before any performance verdict.
# Source after bench-memory-proof.sh; emits no score on incomplete evidence.

bench_score_method() {
  case ${BENCH_DRIVER:-mouse} in
    mouse) printf 'mouse-viewport-v2\n' ;;
    programmatic) printf 'programmatic-viewport-v1\n' ;;
    *) return 2 ;;
  esac
}

bench_hardware_renderer() {
  local renderer=$1
  [ -n "$renderer" ] && [[ $renderer =~ ^[A-Za-z0-9.,_\(\)\ -]+$ ]] || return 1
  case ${renderer,,} in
    *llvmpipe*|*softpipe*|*swrast*|*software*) return 1 ;;
  esac
}

bench_raw_median() {
  cut -f"$1" "$2" | sort -n | awk '{v[NR]=$1} END{if (NR == 3) print v[2]}'
}

bench_absolute_verdict() {
  local results=$1 paint load idle
  paint=$(bench_raw_median 3 "$results")
  load=$(bench_raw_median 6 "$results")
  idle=$(bench_raw_median 7 "$results")
  [[ $paint =~ ^[0-9]+$ && $load =~ ^[0-9]+$ && $idle =~ ^[0-9]+$ ]] || return 1
  if (( paint <= 1000 && load <= 153600 && idle <= 143360 )); then
    printf 'pass\n'
  else
    printf 'fail\n'
  fi
}

bench_proof_score() {
  local results=$1 out=$2 run path key value
  [ "$(wc -l <"$results")" -eq 3 ] || { echo 'benchmark has fewer than three complete rows' >&2; return 1; }
  awk -F '\t' '
    NF != 12 { exit 1 }
    {
      if ($1 != NR) exit 1
      for (i = 2; i <= 12; i++) if ($i !~ /^[0-9]+$/) exit 1
    }
    END { if (NR != 3) exit 1 }
  ' "$results" || { echo 'benchmark raw rows are invalid' >&2; return 1; }
  for run in 1 2 3; do
    path="$out/run$run-proof.txt"
    [ -f "$path" ] && [ ! -L "$path" ] && [ "$(stat -c %a "$path")" = 600 ] || return 1
    for key in proof_status:passed "method_version:$(bench_score_method)" \
      seed_conversations:200 seed_messages_per_conversation:2000 \
      list_frame:1 open_count:10 older_ready:1 newer_ready:1 \
      older_paged:1 newer_paged:1 display_mode:current feature_flags:standard \
      paint_dri_fd:1 load_dri_fd:1; do
      [ "$(proof_value "$path" "${key%%:*}")" = "${key#*:}" ] || {
        echo "run $run lacks required ${key%%:*} proof" >&2; return 1;
      }
    done
    for key in older_unique newer_unique; do
      value=$(proof_value "$path" "$key")
      [[ $value =~ ^[0-9]+$ ]] && (( value >= 1000 )) || return 1
    done
    value=$(proof_value "$path" idle_wait_ms)
    [[ $value =~ ^[0-9]+$ ]] && (( value >= 600000 )) || return 1
    [ "$(proof_value "$path" run)" = "$run" ] || return 1
    [ "$(proof_value "$path" candidate_sha)" = "$BENCH_CANDIDATE_SHA" ] || return 1
    [ "$(proof_value "$path" binary_sha256)" = "$BENCH_BIN_SHA256" ] || return 1
    [ "$(proof_value "$path" renderer)" = "$RENDERER" ] || return 1
    [ "$(proof_value "$path" driver)" = "$DRIVER" ] || return 1
    value=$(proof_value "$path" process_dri_node)
    [[ $value =~ ^renderD[0-9]+$ ]] || return 1
    for ((key=0; key<10; key++)); do
      [ "$(proof_value "$path" "selection_index_$key")" = "$key" ] || return 1
    done
    [ "$(proof_value "$path" paint_ms)" = "$(cut -f3 "$results" | sed -n "${run}p")" ] || return 1
    [ "$(proof_value "$path" load_settled_kb)" = "$(cut -f6 "$results" | sed -n "${run}p")" ] || return 1
    [ "$(proof_value "$path" idle_pss_kb)" = "$(cut -f7 "$results" | sed -n "${run}p")" ] || return 1
  done
}
