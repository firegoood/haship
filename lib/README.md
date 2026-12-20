# lib/

The source of `hashem.sh`. **`hashem.sh` is generated from these files**; do not edit it by hand.

```bash
python3 tools/build_sh.py          # rewrite hashem.sh from lib/*.sh
python3 tools/build_sh.py --check  # CI: fails when hashem.sh is stale
```

The files are joined in file-name order, byte for byte (nothing added, nothing removed), so
`hashem.sh` is still one committed file at the same path. `install.sh`, the updaters and the
release job fetch and ship that single file exactly as before. A file here is not a standalone
script (a function can start in one and be called from another): only the joined result runs.

| file | lines | functions | first functions |
|---|---|---|---|
| `00-header.sh` | 533 | 22 | `gh_mirror_url`, `gh_fetch`, `display_tz_env` … |
| `01-perf-get-enc.sh` | 520 | 28 | `perf_get_enc`, `perf_get_comp`, `perf_set_val` … |
| `02-panel-tls-issue.sh` | 664 | 29 | `panel_tls_issue`, `panel_tls_remove`, `panel_tls_renew` … |
| `03-carrier-apply-active.sh` | 658 | 42 | `carrier_apply_active`, `carrier_cycle_next`, `bundle_make` … |
| `04-cli-dial.sh` | 566 | 19 | `cli_dial`, `menu_dial_route`, `check_root` … |
| `05-cli-spoof.sh` | 555 | 30 | `cli_spoof`, `xray_unzip`, `install_xray_core` … |
| `06-backhaul-write-server-conf.sh` | 644 | 15 | `backhaul_write_server_conf_v2`, `backhaul_write_client_conf_v2`, `backhaul_write_server_conf` … |
| `07-cli-perf.sh` | 635 | 12 | `cli_perf`, `menu_perf`, `wss_front_port` … |
| `08-setup-foreign-server-noninteractive.sh` | 543 | 5 | `setup_foreign_server_noninteractive`, `setup_backhaul_iran_server_noninteractive`, `setup_backhaul_foreign_server_noninteractive` … |
| `09-setup-gre-backhaul-foreign.sh` | 533 | 15 | `setup_gre_backhaul_foreign_server_noninteractive`, `peer_init`, `peer_require_py` … |
| `10-cli-add-backhaul-peer.sh` | 556 | 9 | `cli_add_backhaul_peer`, `cli_edit_peer`, `cli_edit_peer_ports` … |
| `11-check-status.sh` | 613 | 11 | `check_status`, `restart_all`, `ensure_doctor_tools` … |
| `12-uninstall-all.sh` | 605 | 17 | `uninstall_all`, `uninstall_all_force`, `remove_tunnel` … |
| `13-tune-restore.sh` | 557 | 26 | `tune_restore`, `tune_status`, `journald_cap_apply` … |
| `14-install-panel.sh` | 633 | 14 | `install_panel`, `panel_address`, `show_panel_url` … |
| `15-watchdog-scheduled-encrypted-backup.sh` | 730 | 16 | `init_watchdog_json`, `watchdog_get_peer_gre`, `backhaul_session_ok` … |
| `16-backup-now.sh` | 635 | 10 | `backup_now`, `backup_restore`, `install_watchdog_units` … |
| `17-cli-watchdog.sh` | 529 | 14 | `cli_watchdog`, `cli_backup`, `remove_legacy_units` … |
| `18-backhaul-status.sh` | 579 | 32 | `backhaul_status`, `backhaul_show_bundle`, `menu_backhaul` … |
| `19-cluster-pick-mode.sh` | 573 | 16 | `cluster_pick_mode`, `menu_cluster`, `menu_cluster_spoke` … |
| `20-main-menu.sh` | 516 | 13 | `main_menu`, `usage_cli`, `cli_setup_iran` … |
| `21-cli-bagher.sh` | 709 | 13 | `cli_bagher`, `cli_sshfwd`, `pro_ok` … |
| `22-cli-cluster.sh` | 438 | 9 | `cli_cluster`, `hubs_init`, `main_hub_ip` … |
