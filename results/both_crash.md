
server AND sink killed with SIGKILL at independent random times (each every 20-60 ms): 8 clients, 480 workflows of 6 steps, 2 ms per effect; totals over seeds 1-5
| variant | server kills | sink kills | duplicate effects | missing effects | incorrect responses | unrecovered | workflows with any violation |
|---|---|---|---|---|---|---|---|
| retry | 257 | 257 | 6119 | 0 | 1428 | 0 | 1428 / 2400 |
| dedup | 201 | 196 | 4873 | 0 | 1251 | 0 | 1251 / 2400 |
| steps | 162 | 158 | 976 | 0 | 942 | 0 | 942 / 2400 |
| steps-commit-first | 148 | 144 | 7 | 211 | 218 | 0 | 218 / 2400 |
| steps-idem, key written with effect | 171 | 165 | 0 | 0 | 0 | 0 | 0 / 2400 |
| steps-idem, key written after effect | 171 | 166 | 7 | 0 | 7 | 0 | 7 / 2400 |
