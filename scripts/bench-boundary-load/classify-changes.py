#!/usr/bin/env python3
"""
Classify the events a re-pin changed (repin-equivalence.sh), for the record of
2026-12-10 (task 2.7). Stdlib only.

    python -I classify-changes.py OUT_DIR/equivalence.txt ID_SOURCE_TSV

ID_SOURCE_TSV maps each changed event's id to its source_id, so real stored
events can be told from the EQV_ probes (scripts/boundaries/equivalence-probes.sql):

    { echo "CREATE TEMP TABLE changed(id uuid); COPY changed FROM STDIN;"; cat OUT_DIR/changed-ids.txt; echo '\\.';
      echo "SELECT e.id, e.source_id FROM events e JOIN changed USING (id);"; } |
      docker exec -i DB_CONTAINER psql -X -q -A -F "$(printf '\\t')" -U USER -d DB > ID_SOURCE_TSV

Ghana's "Northern East" -> "North East" is the name override decided on
2026-11-29 (P12), listed apart: a database loaded before it shows that change
whatever the files.
"""
import collections, re, sys
eq, idsrc = sys.argv[1], sys.argv[2]
src = {}
for line in open(idsrc, encoding="utf-8"):
    p = line.rstrip("\n").split("\t")
    if len(p) == 2 and re.match(r"^[0-9a-f-]{36}$", p[0]):
        src[p[0]] = p[1]
rows = []
for line in open(eq, encoding="utf-8"):
    m = re.match(r"^\s+([0-9a-f-]{36})\s+(.*?) \| (.*?)\s+->\s+(.*?) \| (.*?)\s*$", line)
    if m:
        rows.append((m.group(1), m.group(2), m.group(3), m.group(4), m.group(5)))
def kind(bc, bs, ac, as_):
    if bc == ac == "Ghana" and bs == "Northern East" and as_ == "North East":
        return "GH override Northern East -> North East (P12, 2026-11-29; the old DB predates it)"
    if bc == ac:
        return f"same country, state changed ({bc})"
    if bc == "<null>":
        return f"gained a country ({ac})"
    if ac == "<null>":
        return f"lost its country (was {bc})"
    return f"changed country {bc} -> {ac}"
real = collections.Counter(); probe = collections.Counter(); detail = []
for i, bc, bs, ac, as_ in rows:
    k = kind(bc, bs, ac, as_)
    s = src.get(i, "?")
    (probe if s.startswith("EQV_") else real)[k] += 1
    if not s.startswith("EQV_"):
        detail.append(f"{s}\t{bc} | {bs}\t->\t{ac} | {as_}")
print(f"changed: {len(rows)} ({sum(real.values())} real events, {sum(probe.values())} probes)")
coarse = collections.Counter()
for c in (real, probe):
    for k, n in c.items():
        coarse[re.sub(r" \(.*", "", k) if not k.startswith("GH override") else "GH override"] += n
print("by kind (real + probes):")
for k, n in sorted(coarse.items(), key=lambda x: -x[1]):
    print(f"  {n:4d}  {k}")
print("real events, each:")
for d in sorted(detail):
    print("  " + d)
print("probes by detail:")
for k, n in sorted(probe.items(), key=lambda x: -x[1]):
    print(f"  {n:4d}  {k}")
