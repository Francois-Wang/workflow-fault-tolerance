
fsync alternation: ONE writer, 40-byte write then fsync, for 2 s, runs interleaved
| pattern | mean fsync ms (median of 5) [min-max] |
|---|---|
| same file every time | 2.54 [2.52-2.56] |
| alternate between two files | 2.53 [2.44-2.64] |
