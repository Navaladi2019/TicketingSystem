# `zip_walk.txt`

````text
go1.27.5
10 entries                                                   0.0 MiB  walk: 10 headers, 0.000 MiB, accepted
1,000 entries                                                0.1 MiB  walk: 1000 headers, 0.000 MiB, accepted
1,001 entries                                                0.1 MiB  walk: 1001 headers, 0.000 MiB, REFUSED: 1,001st header
257,003 entries, no limit on the directory                  24.9 MiB  walk: 1001 headers, 0.000 MiB, REFUSED: 1,001st header
257,003 entries                                             24.9 MiB  walk: 0 headers, 0.000 MiB, REFUSED: directory too large
the same, nested one level: outer                            1.7 MiB  walk: 1 headers, 0.000 MiB, accepted
the same, nested one level: inner                           24.9 MiB  walk: 0 headers, 0.000 MiB, REFUSED: directory too large
end record says 1,000, holds 66,536                          6.3 MiB  walk: 0 headers, 0.000 MiB, REFUSED: directory does not end at the end record
text before the archive                                      0.0 MiB  walk: 0 headers, 0.000 MiB, REFUSED: directory does not end at the end record
135 entries, long names, no limit on the directory          24.9 MiB  walk: 135 headers, 0.000 MiB, accepted
    archive/zip then allocates 33.8 MiB for it
135 entries, long names, directory limit 1 MiB              24.9 MiB  walk: 0 headers, 0.000 MiB, REFUSED: directory too large
1,000 entries, names of 995 bytes                            2.0 MiB  walk: 1000 headers, 0.000 MiB, accepted
    archive/zip then allocates 2.2 MiB for it
````
