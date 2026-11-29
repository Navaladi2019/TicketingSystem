# TICK-747 field-index measurements, raw (2026-11-29T12:01:31Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 5m4s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app plan_cache_mode: plan_cache_mode=force_custom_plan
- other containers at start: [nava-fiperf-pg-61388]
- transport floor (SELECT 1, 8 clients): p50 8.00 ms, p95 14.30 ms
- 8 fields flagged on all 400 ticket types; side rows copied in 7m56s; ANALYZE: rfv_text 191ms, rfv_num 114ms, rfv_ts 172ms, rfv_bool 12.188s
- side tables: rfv_bool 3200000 rows, 258 MB heap, 617 MB indexes; rfv_num 800000 rows, 71 MB heap, 152 MB indexes; rfv_text 1600000 rows, 129 MB heap, 308 MB indexes; rfv_ts 800000 rows, 71 MB heap, 152 MB indexes
- records: 1250 MB heap, 765 MB indexes

- breadth agents (agent-1's principal), records of the large type each sees through any ACL branch:
  - agent-1: 3 groups, 24666 records (6.2%)
  - a25-1: 13 groups, 104490 records (26.1%)
  - a50-1: 25 groups, 200402 records (50.1%)

## TICK-1214 (T9): A3-7 band reruns and the pk fixtures on A3-1's partial slot index, 8 clients, 2s per cell

- large type matches: score<1000 40108, score<2000 79979, score<50 2029, score<500 20292, tier=o1 925, tier=o2 896, tier=v10 39642, tier=v20 79871, tier=v5 20087
- transport floor before (SELECT 1, 8 clients): p50 8.61 ms, p95 16.95 ms: host gate (p50 <= 3 ms) **fails**; other containers: [nava-fiperf-pg-61388]

Control before: ACL p95 547.9 (p50 341.6, n 46) / no ACL p95 403.3 (p50 280.8, n 63)

### Cell 1, band (i″): S1 5% no ACL on side tables (line 350 ms, provisional; a miss moves the range under (iii))

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S1 num lt 5%, no ACL | **860.8** | 636.9 | 25 | **miss** | 7.6 | 0.0 / 199.7 / 22.4 | nested loop: records_pkey 20292, rfv_num_value 20292, groups 53, 20292 inner loops, buffers 81474 | hash: rfv_num_value 20292, records_list_created 19923, buffers 13117 | 0 / 0 |
| S1 text eq 5%, no ACL | **596.4** | 532.8 | 33 | **miss** | 3.1 | 0.0 / 227.2 / 26.2 | nested loop: records_pkey 20087, groups 53, groups_live_key 53, 20087 inner loops, buffers 80646 | hash: rfv_text_value 20087, records_list_created 19965, buffers 13131 | 0 / 0 |

### Cell 2, band (i′): S1 5% with the ACL at 26% and 50% visible (line 350 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S1 num lt 5%, agents seeing 26% | **203.1** | 145.8 | 107 | pass | 3.5 | 0.0 / 16.5 / 30.8 | nested loop: records_list_updated 728, entity_definitions_pkey 51, groups_live_key 51, 874 inner loops, buffers 6456 | hash: rfv_num_value 20292, records_list_group 19394, buffers 12889 | 0 / 0 |
| S1 num lt 5%, agents seeing 50% | **144.9** | 119.3 | 135 | pass | 1.9 | 0.0 / 16.6 / 27.2 | nested loop: records_list_updated 997, entity_definitions_pkey 51, groups_live_key 51, 1129 inner loops, buffers 6594 | hash: rfv_num_value 20292, records_list_group 19375, buffers 12877 | 0 / 0 |
| S1 text eq 5%, agents seeing 26% | **305.6** | 166.5 | 90 | pass | 2.7 | 0.0 / 23.5 / 34.9 | nested loop: records_list_updated 1059, entity_definitions_pkey 51, groups_live_key 51, 1209 inner loops, buffers 9012 | hash: rfv_text_value 20087, records_list_group 19142, buffers 12710 | 0 / 0 |
| S1 text eq 5%, agents seeing 50% | **153.1** | 130.8 | 122 | pass | 2.1 | 0.0 / 14.4 / 25.0 | nested loop: records_list_updated 901, entity_definitions_pkey 51, groups_live_key 51, 1039 inner loops, buffers 6077 | hash: rfv_text_value 20087, records_list_group 18873, buffers 12533 | 0 / 0 |

### Cell 3, band (i): 0.5% with the ACL at 26% and 50% visible (line 350 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S2 num lt 0.5%, agents seeing 26% | **279.2** | 212.6 | 77 | pass | 2.2 | 0.0 / 25.0 / 53.6 | hash: rfv_num_value 4058, records_list_requester 382, records_list_assignee 52, 2188 inner loops, buffers 9331 | hash: records_list_group 104054, rfv_num_value 4058, records_list_requester 382, 57 inner loops, buffers 68369 | 0 / 0 |
| S2 num lt 0.5%, agents seeing 50% | **429.5** | 299.0 | 56 | **miss** | 2.2 | 0.0 / 32.0 / 108.9 | hash: rfv_num_value 4058, records_list_requester 256, entity_definitions_pkey 51, 2166 inner loops, buffers 9271 | hash: records_list_group 200113, rfv_num_value 4058, records_list_requester 256, 35 inner loops, buffers 130848 | 0 / 0 |
| S2 text in (o1, o2) 0.47%, agents seeing 26% | **325.9** | 272.2 | 63 | pass (provisional) | 2.8 | 0.0 / 27.7 / 65.6 | hash: rfv_text_value 5463, records_list_requester 382, records_list_assignee 52, 1928 inner loops, buffers 8326 | hash: records_list_group 104054, rfv_text_value 5463, records_list_requester 382, 5 inner loops, buffers 68196 | 0 / 0 |
| S2 text in (o1, o2) 0.47%, agents seeing 50% | **301.1** | 222.7 | 79 | pass | 2.4 | 0.0 / 35.0 / 26.9 | hash: rfv_text_value 5463, records_pkey 1821, records_list_requester 256, 1926 inner loops, buffers 8346 | hash: rfv_text_value 5463, records_pkey 1821, records_list_requester 256, 1824 inner loops, buffers 8040 | 0 / 0 |

Against 150 ms (for the record): cell 2: S1 num lt 5%, agents seeing 26% **miss**; S1 num lt 5%, agents seeing 50% pass (provisional); S1 text eq 5%, agents seeing 26% **miss**; S1 text eq 5%, agents seeing 50% **miss** (provisional). Cell 3: S2 num lt 0.5%, agents seeing 26% **miss**; S2 num lt 0.5%, agents seeing 50% **miss**; S2 text in (o1, o2) 0.47%, agents seeing 26% **miss**; S2 text in (o1, o2) 0.47%, agents seeing 50% **miss**.

- pk fixture (value: side rows, visible to a6 / a50): 3: 200000, 15819 / 133409; 4: 123921, 7869 / 62488; 10: 26593, 0 / 0; 20: 21487, 494 / 494; 30: 19999, 0 / 0; 40: 8000, 484 / 4011
- 40's updated_at: 2025-10-01 00:03:12.330002+00 .. 2025-10-22 10:04:20.605855+00; the type's: 2025-10-01 00:03:12.330002+00 .. 2026-10-01 00:00:00+00

- slot shape (pk fixture, px_num_1 / px_num_2 / px_text_1, VACUUM FULL, partial indexes, prewarm) in 2m51s; records: 1250 MB heap, 699 MB indexes; partial indexes: t9_px_num_1_grp 40 MB, t9_px_num_2_grp 40 MB, t9_px_text_1_grp 40 MB

### Cell 4, U2: arm (b)+group, 10% and 20% with the ACL, partial slot index (line 150 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| slot num lt 10%, agents seeing 6% | **414.8** | 234.8 | 68 | **miss** | 1.1 | 0.0 / 11.5 / 8.5 | nested loop: t9_px_num_1_grp 2401, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 4824 | nested loop: t9_px_num_1_grp 1001, buffers 11312 | 0 / 0 |
| slot num lt 10%, agents seeing 26% | **484.9** | 291.7 | 53 | **miss** | 2.1 | 0.0 / 57.4 / 2.3 | nested loop: records 10449, t9_px_num_1_grp 10449, entity_definitions_pkey 51, 105 inner loops, buffers 17314 | nested loop: t9_px_num_1_grp 1001, buffers 2505 | 0 / 0 |
| slot num lt 10%, agents seeing 50% | **265.6** | 119.9 | 122 | **miss** | 1.8 | 0.0 / 3.5 / 2.4 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 1424 | nested loop: t9_px_num_1_grp 1001, buffers 1308 | 0 / 0 |
| slot num lt 20%, agents seeing 6% | **211.8** | 161.1 | 101 | **miss** | 1.6 | 0.0 / 22.1 / 9.4 | nested loop: t9_px_num_1_grp 4853, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 9262 | nested loop: t9_px_num_1_grp 1001, buffers 11312 | 0 / 0 |
| slot num lt 20%, agents seeing 26% | **164.6** | 107.6 | 151 | **miss** (provisional) | 1.7 | 0.0 / 6.4 / 2.2 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 1373 | nested loop: t9_px_num_1_grp 1001, buffers 2505 | 0 / 0 |
| slot num lt 20%, agents seeing 50% | **183.4** | 114.1 | 137 | **miss** | 1.2 | 0.0 / 5.2 / 4.2 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 914 | nested loop: t9_px_num_1_grp 1001, buffers 1308 | 0 / 0 |
| slot text eq 10%, agents seeing 6% | **169.4** | 113.3 | 143 | **miss** | 1.1 | 0.0 / 7.0 / 1.9 | nested loop: t9_px_text_1_grp 2355, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 2778 | nested loop: t9_px_text_1_grp 1001, buffers 678 | 0 / 0 |
| slot text eq 10%, agents seeing 26% | **289.2** | 145.1 | 98 | **miss** | 1.6 | 0.0 / 25.4 / 1.8 | nested loop: records 10278, t9_px_text_1_grp 10278, entity_definitions_pkey 51, 105 inner loops, buffers 10239 | nested loop: t9_px_text_1_grp 1001, buffers 670 | 0 / 0 |
| slot text eq 10%, agents seeing 50% | **170.8** | 87.2 | 168 | **miss** | 1.2 | 0.0 / 4.2 / 2.2 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 1336 | nested loop: t9_px_text_1_grp 1001, buffers 653 | 0 / 0 |
| slot text eq 20%, agents seeing 6% | **231.3** | 159.1 | 103 | **miss** | 1.1 | 0.0 / 21.5 / 4.2 | nested loop: records 4857, t9_px_text_1_grp 4857, entity_definitions_pkey 51, 105 inner loops, buffers 5162 | nested loop: t9_px_text_1_grp 1001, buffers 660 | 0 / 0 |
| slot text eq 20%, agents seeing 26% | **211.3** | 108.1 | 139 | **miss** | 1.1 | 0.0 / 3.3 / 4.6 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 1435 | nested loop: t9_px_text_1_grp 1001, buffers 653 | 0 / 0 |
| slot text eq 20%, agents seeing 50% | **213.4** | 116.3 | 127 | **miss** | 1.1 | 0.0 / 5.8 / 4.4 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 998 | nested loop: t9_px_text_1_grp 1001, buffers 653 | 0 / 0 |

### Cell 5, U1: the 11 pk fixtures on px_num_2's partial index (line 150 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| partial A1-6 (3) anti-correlated 2% (8,000 oldest), a6 | **258.3** | 113.7 | 128 | **miss** | 1.8 | 0.0 / 3.0 / 4.9 | nested loop: t9_px_num_2_grp 475, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1406 | nested loop: t9_px_num_2_grp 475, records_list_requester 9, record_shares 3, 3 inner loops, buffers 940 | 0 / 0 |
| partial A1-6 (3) anti-correlated 2% (8,000 oldest), a50 | **230.0** | 128.1 | 120 | **miss** | 1.1 | 0.0 / 15.0 / 4.4 | nested loop: records 4004, t9_px_num_2_grp 4004, entity_definitions_pkey 51, 105 inner loops, buffers 2672 | nested loop: t9_px_num_2_grp 1001, buffers 693 | 0 / 0 |
| partial A1-6 (3) anti-correlated 2% (8,000 oldest), no ACL | **196.3** | 147.7 | 118 | **miss** | 1.7 | 0.0 / 25.0 / 0.5 | nested loop: records 8000, t9_px_num_2_grp 8000, groups 53, buffers 1814 | join: t9_px_num_2_grp 1001, buffers 704 | 0 / 0 |
| partial none visible (26,593), a6 | **83.8** | 35.9 | 384 | pass | 1.7 | 0.0 / 2.9 / 0.0 | nested loop: record_shares 3, record_shares_principal 3, records_list_assignee 0, 3 inner loops, buffers 628 | - | 0 / 0 |
| partial none visible (26,593), a50 | **56.6** | 28.4 | 478 | pass | 1.7 | 0.0 / 3.3 / 0.0 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 738 | - | 0 / 0 |
| partial partly correlated (494 of 21,487 visible to a6), a6 | **228.3** | 139.6 | 111 | **miss** | 1.7 | 0.0 / 3.3 / 2.8 | nested loop: t9_px_num_2_grp 479, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 910 | nested loop: t9_px_num_2_grp 479, records_list_requester 14, record_shares 3, 3 inner loops, buffers 948 | 0 / 0 |
| partial partly correlated (494 of 21,487 visible to a6), a50 | **341.9** | 159.8 | 86 | **miss** | 1.8 | 0.0 / 3.6 / 2.6 | nested loop: records 487, t9_px_num_2_grp 487, entity_definitions_pkey 51, 105 inner loops, buffers 1128 | nested loop: t9_px_num_2_grp 487, records_list_requester 7, record_shares 3, 3 inner loops, buffers 1064 | 0 / 0 |
| partial 19,999 invisible side rows, a6 | **72.5** | 36.9 | 384 | pass | 1.7 | 0.0 / 3.0 / 0.0 | nested loop: record_shares 3, record_shares_principal 3, records_list_assignee 0, 3 inner loops, buffers 628 | - | 0 / 0 |
| partial 19,999 invisible side rows, a50 | **95.4** | 45.2 | 303 | pass | 2.1 | 0.0 / 2.9 / 0.0 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 738 | - | 0 / 0 |
| partial broad 50% (200,000), a6 | **242.0** | 158.5 | 98 | **miss** | 1.8 | 0.0 / 46.7 / 2.4 | nested loop: records 15482, t9_px_num_2_grp 15482, entity_definitions_pkey 51, 105 inner loops, buffers 14645 | nested loop: t9_px_num_2_grp 1001, buffers 645 | 0 / 0 |
| partial broad 50% (200,000), a50 | **174.3** | 96.8 | 160 | **miss** | 1.7 | 0.0 / 2.5 / 2.1 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 563 | nested loop: t9_px_num_2_grp 1001, buffers 656 | 0 / 0 |

| Fixture | Partial: reads t9_px_num_2_grp | Full: reads t9_px_num_2_grp_full | Partial page plan | Full page plan | Same |
| --- | --- | --- | --- | --- | --- |
| A1-6 (3) anti-correlated 2% (8,000 oldest), a6 | true | true | nested loop: t9_px_num_2_grp 475, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1406 | nested loop: t9_px_num_2_grp 475, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1410 | true |
| A1-6 (3) anti-correlated 2% (8,000 oldest), a50 | false | false | nested loop: records 4004, t9_px_num_2_grp 4004, entity_definitions_pkey 51, 105 inner loops, buffers 2672 | nested loop: records 4004, t9_px_num_2_grp 4004, entity_definitions_pkey 51, 105 inner loops, buffers 2698 | true |
| A1-6 (3) anti-correlated 2% (8,000 oldest), no ACL | false | false | nested loop: records 8000, t9_px_num_2_grp 8000, groups 53, buffers 1814 | nested loop: records 8000, t9_px_num_2_grp 8000, groups 53, buffers 1816 | true |
| none visible (26,593), a6 | true | true | nested loop: record_shares 3, record_shares_principal 3, records_list_assignee 0, 3 inner loops, buffers 628 | nested loop: record_shares 3, record_shares_principal 3, records_list_assignee 0, 3 inner loops, buffers 632 | true |
| none visible (26,593), a50 | false | false | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 738 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 764 | true |
| partly correlated (494 of 21,487 visible to a6), a6 | true | true | nested loop: t9_px_num_2_grp 479, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 910 | nested loop: t9_px_num_2_grp 479, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 915 | true |
| partly correlated (494 of 21,487 visible to a6), a50 | false | false | nested loop: records 487, t9_px_num_2_grp 487, entity_definitions_pkey 51, 105 inner loops, buffers 1128 | nested loop: records 487, t9_px_num_2_grp 487, entity_definitions_pkey 51, 105 inner loops, buffers 1155 | true |
| 19,999 invisible side rows, a6 | true | true | nested loop: record_shares 3, record_shares_principal 3, records_list_assignee 0, 3 inner loops, buffers 628 | nested loop: record_shares 3, record_shares_principal 3, records_list_assignee 0, 3 inner loops, buffers 632 | true |
| 19,999 invisible side rows, a50 | false | false | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 738 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 764 | true |
| broad 50% (200,000), a6 | false | false | nested loop: records 15482, t9_px_num_2_grp 15482, entity_definitions_pkey 51, 105 inner loops, buffers 14645 | nested loop: records 15482, t9_px_num_2_grp 15482, entity_definitions_pkey 51, 105 inner loops, buffers 14649 | true |
| broad 50% (200,000), a50 | false | false | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 563 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 563 | true |

### Cell 6, U5: the requester / assignee / shared branch only (heavy requesters), partial slot index (line 150 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| requesters anti-correlated 2% (pk 40) | **140.8** | 57.8 | 244 | pass (provisional) | 1.1 | 0.0 / 8.9 / 9.3 | nested loop: records_list_requester 5568, records 125, entity_definitions_pkey 51, 102 inner loops, buffers 5851 | nested loop: records_list_requester 5568, records 125, records_list_assignee 4, buffers 5548 | 0 / 0 |
| requesters broad 50% (pk 3) | **154.4** | 91.6 | 160 | **miss** (provisional) | 1.2 | 0.0 / 1.8 / 7.6 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_requester 51, 102 inner loops, buffers 409 | nested loop: records_list_requester 5568, records 1001, buffers 1978 | 0 / 0 |

Control after: ACL p95 135.9 / no ACL p95 206.7
- transport floor after (SELECT 1, 8 clients): p50 1.68 ms, p95 2.45 ms: host gate (p50 <= 3 ms) passes; other containers: [nava-fiperf-pg-61388]

### Verdicts (A1-8 rule: within 10% of the line is provisional)

- **Band (i″), 2–5% without an ACL:** **miss: 2–5% no-ACL moves under band (iii)** (no higher line). Worst cell: S1 num lt 5%, no ACL 860.8 vs 350: **miss**.
- **Band (i′), 5% with the ACL at 26% / 50% visible:** holds at 350 ms at broader visibility. Worst cell: S1 text eq 5%, agents seeing 26% 305.6 vs 350: pass.
- **Band (i), 0.5% with the ACL at 26% / 50% visible:** **miss**. Worst cell: S2 num lt 0.5%, agents seeing 50% 429.5 vs 350: **miss**.
- **U2, arm (b)+group at 10% / 20% with the ACL:** **miss**. Worst cell: slot num lt 10%, agents seeing 26% 484.9 vs 150: **miss**.
- **U1 (partial index matched as the full one):** holds: the partial index is read wherever the full index is.
- **Cell 5, the 11 pk fixtures on the partial slot index:** **miss**. Worst cell: partial partly correlated (494 of 21,487 visible to a6), a50 341.9 vs 150: **miss**.
- **U5, non-group ACL branch (P3-36 "mine"; ADR-010's region shape is not in this fixture):** **miss**. Worst cell: requesters broad 50% (pk 3) 154.4 vs 150: **miss** (provisional) (provisional: within 10% of the line).
