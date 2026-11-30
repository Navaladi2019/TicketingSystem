# TICK-747 field-index measurements, raw (2026-11-29T14:02:10Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 3m11s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app plan_cache_mode: plan_cache_mode=force_custom_plan
- other containers at start: []
- transport floor (SELECT 1, 8 clients): p50 0.56 ms, p95 1.23 ms
- 8 fields flagged on all 400 ticket types; side rows copied in 5m3s; ANALYZE: rfv_text 217ms, rfv_num 107ms, rfv_ts 84ms, rfv_bool 7.114s
- side tables: rfv_bool 3200000 rows, 258 MB heap, 618 MB indexes; rfv_num 800000 rows, 71 MB heap, 153 MB indexes; rfv_text 1600000 rows, 129 MB heap, 308 MB indexes; rfv_ts 800000 rows, 71 MB heap, 153 MB indexes
- records: 1250 MB heap, 764 MB indexes

- breadth agents (agent-1's principal), records of the large type each sees through any ACL branch:
  - agent-1: 3 groups, 24666 records (6.2%)
  - a25-1: 13 groups, 104490 records (26.1%)
  - a50-1: 25 groups, 200402 records (50.1%)

## TICK-1214 (T9): A3-7 band reruns and the pk fixtures on A3-1's partial slot index, 8 clients, 20s per cell

- large type matches: score<1000 40108, score<2000 79979, score<50 2029, score<500 20292, tier=o1 925, tier=o2 896, tier=v10 39642, tier=v20 79871, tier=v5 20087
- transport floor before (SELECT 1, 8 clients): p50 0.59 ms, p95 1.15 ms: host gate (p50 <= 3 ms) passes; other containers: []

Control before: ACL p95 97.0 (p50 52.0, n 2769) / no ACL p95 108.5 (p50 61.0, n 2522)

### Cell 1, band (i″): S1 5% no ACL on side tables (line 350 ms, provisional; a miss moves the range under (iii))

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S1 num lt 5%, no ACL | **445.4** | 327.9 | 472 | **miss** | 1.1 | 0.0 / 128.0 / 12.3 | nested loop: records_pkey 20292, rfv_num_value 20292, groups 53, 20292 inner loops, buffers 81481 | hash: rfv_num_value 20292, records_list_created 19923, buffers 13124 | 0 / 0 |
| S1 text eq 5%, no ACL | **348.8** | 312.3 | 517 | pass (provisional) | 1.1 | 0.0 / 123.0 / 12.4 | nested loop: records_pkey 20087, groups 53, groups_live_key 53, 20087 inner loops, buffers 80646 | hash: rfv_text_value 20087, records_list_created 19965, buffers 13131 | 0 / 0 |

### Cell 2, band (i′): S1 5% with the ACL at 26% and 50% visible (line 350 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S1 num lt 5%, agents seeing 26% | **137.7** | 95.8 | 1576 | pass | 1.1 | 0.0 / 13.3 / 18.6 | nested loop: records_list_updated 728, entity_definitions_pkey 51, groups_live_key 51, 874 inner loops, buffers 6456 | hash: rfv_num_value 20292, records_list_group 19394, buffers 12896 | 0 / 0 |
| S1 num lt 5%, agents seeing 50% | **132.4** | 96.5 | 1598 | pass | 1.1 | 0.0 / 12.0 / 20.0 | nested loop: records_list_updated 997, entity_definitions_pkey 51, groups_live_key 51, 1129 inner loops, buffers 6594 | hash: rfv_num_value 20292, records_list_group 19375, buffers 12884 | 0 / 0 |
| S1 text eq 5%, agents seeing 26% | **160.0** | 105.6 | 1426 | pass | 1.1 | 0.0 / 14.9 / 16.5 | nested loop: records_list_updated 1059, entity_definitions_pkey 51, groups_live_key 51, 1209 inner loops, buffers 9012 | hash: rfv_text_value 20087, records_list_group 19142, buffers 12710 | 0 / 0 |
| S1 text eq 5%, agents seeing 50% | **137.4** | 97.2 | 1584 | pass | 1.1 | 0.0 / 12.4 / 20.8 | nested loop: records_list_updated 901, entity_definitions_pkey 51, groups_live_key 51, 1039 inner loops, buffers 6077 | hash: rfv_text_value 20087, records_list_group 18873, buffers 12533 | 0 / 0 |

### Cell 3, band (i): 0.5% with the ACL at 26% and 50% visible (line 350 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S2 num lt 0.5%, agents seeing 26% | **240.2** | 177.6 | 869 | pass | 0.9 | 0.0 / 21.4 / 43.8 | hash: rfv_num_value 4058, records_list_requester 513, records 382, 2188 inner loops, buffers 9333 | hash: records_list_group 104054, rfv_num_value 4058, records_list_requester 513, 57 inner loops, buffers 68371 | 0 / 0 |
| S2 num lt 0.5%, agents seeing 50% | **243.9** | 216.7 | 729 | pass | 1.1 | 0.0 / 22.6 / 80.8 | hash: rfv_num_value 4058, records_list_requester 513, records 256, 2166 inner loops, buffers 9273 | hash: records_list_group 200113, rfv_num_value 4058, records_list_requester 513, 35 inner loops, buffers 130850 | 0 / 0 |
| S2 text in (o1, o2) 0.47%, agents seeing 26% | **262.2** | 186.4 | 820 | pass | 1.2 | 0.0 / 20.4 / 52.3 | hash: rfv_text_value 5463, records_list_requester 513, records 382, 1928 inner loops, buffers 8315 | hash: records_list_group 104054, rfv_text_value 5463, records_list_requester 513, 5 inner loops, buffers 68185 | 0 / 0 |
| S2 text in (o1, o2) 0.47%, agents seeing 50% | **159.2** | 115.4 | 1336 | pass | 1.7 | 0.0 / 26.0 / 29.7 | hash: rfv_text_value 5463, records_pkey 1821, records_list_requester 513, 1926 inner loops, buffers 8335 | hash: rfv_text_value 5463, records_pkey 1821, records_list_requester 513, 1824 inner loops, buffers 8029 | 0 / 0 |

Against 150 ms (for the record): cell 2: S1 num lt 5%, agents seeing 26% pass (provisional); S1 num lt 5%, agents seeing 50% pass; S1 text eq 5%, agents seeing 26% **miss** (provisional); S1 text eq 5%, agents seeing 50% pass (provisional). Cell 3: S2 num lt 0.5%, agents seeing 26% **miss**; S2 num lt 0.5%, agents seeing 50% **miss**; S2 text in (o1, o2) 0.47%, agents seeing 26% **miss**; S2 text in (o1, o2) 0.47%, agents seeing 50% **miss** (provisional).

- pk fixture (value: side rows, visible to a6 / a50): 3: 200000, 15819 / 133409; 4: 123921, 7869 / 62488; 10: 26593, 0 / 0; 20: 21487, 494 / 494; 30: 19999, 0 / 0; 40: 8000, 484 / 4011
- 40's updated_at: 2025-10-01 00:03:12.330002+00 .. 2025-10-22 10:04:20.605855+00; the type's: 2025-10-01 00:03:12.330002+00 .. 2026-10-01 00:00:00+00

- slot shape (pk fixture, px_num_1 / px_num_2 / px_text_1, VACUUM FULL, partial indexes, prewarm) in 2m35s; records: 1250 MB heap, 699 MB indexes; partial indexes: t9_px_num_1_grp 40 MB, t9_px_num_2_grp 40 MB, t9_px_text_1_grp 40 MB

### Cell 4, U2: arm (b)+group, 10% and 20% with the ACL, partial slot index (line 150 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| slot num lt 10%, agents seeing 6% | **144.2** | 100.9 | 1534 | pass (provisional) | 1.1 | 0.0 / 19.4 / 8.4 | nested loop: t9_px_num_1_grp 2401, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 4824 | nested loop: t9_px_num_1_grp 1001, buffers 11312 | 0 / 0 |
| slot num lt 10%, agents seeing 26% | **201.7** | 150.6 | 1028 | **miss** | 1.7 | 0.0 / 45.9 / 2.8 | nested loop: records 10449, t9_px_num_1_grp 10449, entity_definitions_pkey 51, 105 inner loops, buffers 17314 | nested loop: t9_px_num_1_grp 1001, buffers 2505 | 0 / 0 |
| slot num lt 10%, agents seeing 50% | **131.3** | 69.3 | 2126 | pass | 1.8 | 0.0 / 8.4 / 3.0 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 1424 | nested loop: t9_px_num_1_grp 1001, buffers 1308 | 0 / 0 |
| slot num lt 20%, agents seeing 6% | **161.8** | 121.6 | 1275 | **miss** (provisional) | 1.7 | 0.0 / 33.9 / 6.6 | nested loop: records 4853, t9_px_num_1_grp 4853, entity_definitions_pkey 51, 105 inner loops, buffers 9136 | nested loop: t9_px_num_1_grp 1001, buffers 11312 | 0 / 0 |
| slot num lt 20%, agents seeing 26% | **136.1** | 78.2 | 1885 | pass (provisional) | 1.1 | 0.0 / 5.0 / 3.8 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 1373 | nested loop: t9_px_num_1_grp 1001, buffers 2505 | 0 / 0 |
| slot num lt 20%, agents seeing 50% | **133.7** | 75.4 | 1952 | pass | 1.7 | 0.0 / 5.0 / 4.9 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 914 | nested loop: t9_px_num_1_grp 1001, buffers 1308 | 0 / 0 |
| slot text eq 10%, agents seeing 6% | **141.9** | 88.5 | 1713 | pass (provisional) | 2.0 | 0.0 / 9.1 / 2.5 | nested loop: records 2355, t9_px_text_1_grp 2355, entity_definitions_pkey 51, 105 inner loops, buffers 2749 | nested loop: t9_px_text_1_grp 1001, buffers 678 | 0 / 0 |
| slot text eq 10%, agents seeing 26% | **168.9** | 118.8 | 1287 | **miss** | 2.0 | 0.0 / 31.4 / 2.3 | nested loop: records 10278, t9_px_text_1_grp 10278, entity_definitions_pkey 51, 105 inner loops, buffers 10239 | nested loop: t9_px_text_1_grp 1001, buffers 670 | 0 / 0 |
| slot text eq 10%, agents seeing 50% | **199.8** | 147.2 | 1033 | **miss** | 1.7 | 0.0 / 48.0 / 2.3 | nested loop: records 19908, t9_px_text_1_grp 19908, entity_definitions_pkey 51, 105 inner loops, buffers 18406 | nested loop: t9_px_text_1_grp 1001, buffers 653 | 0 / 0 |
| slot text eq 20%, agents seeing 6% | **134.6** | 82.1 | 1794 | pass | 1.3 | 0.0 / 14.2 / 2.2 | nested loop: records 4857, t9_px_text_1_grp 4857, entity_definitions_pkey 51, 105 inner loops, buffers 5162 | nested loop: t9_px_text_1_grp 1001, buffers 660 | 0 / 0 |
| slot text eq 20%, agents seeing 26% | **118.1** | 64.7 | 2231 | pass | 1.1 | 0.0 / 4.2 / 2.6 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 1435 | nested loop: t9_px_text_1_grp 1001, buffers 653 | 0 / 0 |
| slot text eq 20%, agents seeing 50% | **127.0** | 80.2 | 1909 | pass | 2.2 | 0.0 / 3.7 / 3.5 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 998 | nested loop: t9_px_text_1_grp 1001, buffers 653 | 0 / 0 |

### Cell 5, U1: the 11 pk fixtures on px_num_2's partial index (line 150 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| partial A1-6 (3) anti-correlated 2% (8,000 oldest), a6 | **130.0** | 85.9 | 1759 | pass | 1.5 | 0.0 / 9.0 / 4.7 | nested loop: t9_px_num_2_grp 475, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1407 | nested loop: t9_px_num_2_grp 475, records_list_requester 9, record_shares 3, 3 inner loops, buffers 940 | 0 / 0 |
| partial A1-6 (3) anti-correlated 2% (8,000 oldest), a50 | **148.9** | 99.6 | 1505 | pass (provisional) | 2.3 | 0.0 / 14.0 / 4.4 | nested loop: records 4004, t9_px_num_2_grp 4004, entity_definitions_pkey 51, 105 inner loops, buffers 2673 | nested loop: t9_px_num_2_grp 1001, buffers 693 | 0 / 0 |
| partial A1-6 (3) anti-correlated 2% (8,000 oldest), no ACL | **155.4** | 110.3 | 1397 | **miss** (provisional) | 2.6 | 0.0 / 33.6 / 1.2 | nested loop: records 8000, t9_px_num_2_grp 8000, groups 53, buffers 1814 | join: t9_px_num_2_grp 1001, buffers 704 | 0 / 0 |
| partial none visible (26,593), a6 | **48.8** | 34.0 | 4393 | pass | 2.3 | 0.0 / 4.2 / 0.0 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 628 | - | 0 / 0 |
| partial none visible (26,593), a50 | **48.6** | 34.0 | 4399 | pass | 2.4 | 0.0 / 3.9 / 0.0 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 738 | - | 0 / 0 |
| partial partly correlated (494 of 21,487 visible to a6), a6 | **113.8** | 76.3 | 1968 | pass | 2.0 | 0.0 / 6.4 / 3.5 | nested loop: records 479, t9_px_num_2_grp 479, entity_definitions_pkey 51, 105 inner loops, buffers 903 | nested loop: t9_px_num_2_grp 479, records_list_requester 14, record_shares 3, 3 inner loops, buffers 948 | 0 / 0 |
| partial partly correlated (494 of 21,487 visible to a6), a50 | **128.4** | 78.9 | 1911 | pass | 2.6 | 0.0 / 4.6 / 3.7 | nested loop: records 487, t9_px_num_2_grp 487, entity_definitions_pkey 51, 105 inner loops, buffers 1128 | nested loop: t9_px_num_2_grp 487, records_list_requester 7, record_shares 3, 3 inner loops, buffers 1064 | 0 / 0 |
| partial 19,999 invisible side rows, a6 | **53.0** | 29.5 | 4827 | pass | 1.1 | 0.0 / 3.3 / 0.0 | nested loop: record_shares 3, record_shares_principal 3, records_list_assignee 0, 3 inner loops, buffers 628 | - | 0 / 0 |
| partial 19,999 invisible side rows, a50 | **107.0** | 29.0 | 3952 | pass | 1.7 | 0.0 / 6.8 / 0.0 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 738 | - | 0 / 0 |
| partial broad 50% (200,000), a6 | **193.2** | 136.7 | 1111 | **miss** | 2.8 | 0.0 / 40.1 / 2.0 | nested loop: records 15482, t9_px_num_2_grp 15482, entity_definitions_pkey 51, 105 inner loops, buffers 14645 | nested loop: t9_px_num_2_grp 1001, buffers 645 | 0 / 0 |
| partial broad 50% (200,000), a50 | **123.7** | 76.1 | 1998 | pass | 1.2 | 0.0 / 6.4 / 4.3 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 563 | nested loop: t9_px_num_2_grp 1001, buffers 656 | 0 / 0 |

| Fixture | Partial: reads t9_px_num_2_grp | Full: reads t9_px_num_2_grp_full | Partial page plan | Full page plan | Same |
| --- | --- | --- | --- | --- | --- |
| A1-6 (3) anti-correlated 2% (8,000 oldest), a6 | true | true | nested loop: t9_px_num_2_grp 475, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1407 | nested loop: t9_px_num_2_grp 475, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1411 | true |
| A1-6 (3) anti-correlated 2% (8,000 oldest), a50 | true | true | nested loop: records 4004, t9_px_num_2_grp 4004, entity_definitions_pkey 51, 105 inner loops, buffers 2673 | nested loop: records 4004, t9_px_num_2_grp 4004, entity_definitions_pkey 51, 105 inner loops, buffers 2697 | true |
| A1-6 (3) anti-correlated 2% (8,000 oldest), no ACL | true | true | nested loop: records 8000, t9_px_num_2_grp 8000, groups 53, buffers 1814 | nested loop: records 8000, t9_px_num_2_grp 8000, groups 53, buffers 1815 | true |
| none visible (26,593), a6 | true | true | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 628 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 632 | true |
| none visible (26,593), a50 | true | true | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 738 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 764 | true |
| partly correlated (494 of 21,487 visible to a6), a6 | true | true | nested loop: records 479, t9_px_num_2_grp 479, entity_definitions_pkey 51, 105 inner loops, buffers 903 | nested loop: records 479, t9_px_num_2_grp 479, entity_definitions_pkey 51, 105 inner loops, buffers 908 | true |
| partly correlated (494 of 21,487 visible to a6), a50 | true | true | nested loop: records 487, t9_px_num_2_grp 487, entity_definitions_pkey 51, 105 inner loops, buffers 1128 | nested loop: records 487, t9_px_num_2_grp 487, entity_definitions_pkey 51, 105 inner loops, buffers 1155 | true |
| 19,999 invisible side rows, a6 | true | true | nested loop: record_shares 3, record_shares_principal 3, records_list_assignee 0, 3 inner loops, buffers 628 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 632 | true |
| 19,999 invisible side rows, a50 | true | true | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 738 | nested loop: record_shares 3, record_shares_principal 3, records 0, 3 inner loops, buffers 764 | true |
| broad 50% (200,000), a6 | true | true | nested loop: records 15482, t9_px_num_2_grp 15482, entity_definitions_pkey 51, 105 inner loops, buffers 14645 | nested loop: records 15482, t9_px_num_2_grp 15482, entity_definitions_pkey 51, 105 inner loops, buffers 14649 | true |
| broad 50% (200,000), a50 | false | false | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 563 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, 105 inner loops, buffers 563 | true |

### Cell 6, U5: the requester / assignee / shared branch only (heavy requesters), partial slot index (line 150 ms)

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| requesters anti-correlated 2% (pk 40) | **121.4** | 54.2 | 2490 | pass | 1.1 | 0.0 / 12.9 / 9.8 | nested loop: records_list_requester 5568, records 125, entity_definitions_pkey 51, 102 inner loops, buffers 5851 | nested loop: records_list_requester 5568, records 125, records_list_assignee 4, buffers 5548 | 0 / 0 |
| requesters broad 50% (pk 3) | **117.4** | 75.7 | 2048 | pass | 1.1 | 0.0 / 3.0 / 7.8 | nested loop: entity_definitions_pkey 51, groups_live_key 51, records_list_requester 51, 102 inner loops, buffers 409 | nested loop: records_list_requester 5568, records 1001, buffers 1978 | 0 / 0 |

Control after: ACL p95 112.2 / no ACL p95 111.6
- transport floor after (SELECT 1, 8 clients): p50 2.19 ms, p95 4.03 ms: host gate (p50 <= 3 ms) passes; other containers: []

### Verdicts (A1-8 rule: within 10% of the line is provisional)

- **Band (i″), 2–5% without an ACL:** **miss: 2–5% no-ACL moves under band (iii)** (no higher line). Worst cell: S1 num lt 5%, no ACL 445.4 vs 350: **miss**.
- **Band (i′), 5% with the ACL at 26% / 50% visible:** holds at 350 ms at broader visibility. Worst cell: S1 text eq 5%, agents seeing 26% 160.0 vs 350: pass.
- **Band (i), 0.5% with the ACL at 26% / 50% visible:** holds at 350 ms. Worst cell: S2 text in (o1, o2) 0.47%, agents seeing 26% 262.2 vs 350: pass.
- **U2, arm (b)+group at 10% / 20% with the ACL:** **miss**. Worst cell: slot num lt 10%, agents seeing 26% 201.7 vs 150: **miss**.
- **U1 (partial index matched as the full one):** holds: the partial index is read wherever the full index is.
- **Cell 5, the 11 pk fixtures on the partial slot index:** **miss**. Worst cell: partial broad 50% (200,000), a6 193.2 vs 150: **miss**.
- **U5, non-group ACL branch (P3-36 "mine"; ADR-010's region shape is not in this fixture):** holds at 150 ms. Worst cell: requesters anti-correlated 2% (pk 40) 121.4 vs 150: pass.
