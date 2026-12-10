#!/usr/bin/env python3
"""
Prepare the ICD-10-CM code table for biotree ingestion.

CMS publishes the code descriptions as a ZIP containing fixed-width text files
(`icd10cm_order_YYYY.txt`: order number, code, HIPAA-billable flag, short and
long description). This script downloads that ZIP once, extracts the order file
and streams it into a plain TSV:

    raw_data/icd10/icd10cm_order.tsv.gz
    code<TAB>billable<TAB>short_description<TAB>long_description

The Go parser (src/update/icd10.go) inserts the conventional dot and derives
parents; keeping the file form here means a byte-faithful copy of the CMS source.
Rows with billable=0 are category/header rows and are kept (MONDO/Orphanet link
to some of them).

Source/licence: CMS/CDC, US government work — public domain. The year's ZIP is
cached under raw_data/icd10/ so re-preparing does not re-download.

Usage (from the repo root):
    python3 src/scripts/icd10/icd10_prepare.py [--year 2027]

Requires: only the Python standard library.
"""
import argparse
import gzip
import io
import os
import sys
import urllib.request
import zipfile

OUT_DIR = os.path.join("raw_data", "icd10")
BASE = "https://www.cms.gov/files/zip/{year}-code-descriptions-tabular-order.zip"

# Fixed-width columns of icd10cm_order_YYYY.txt (0-based slices, 1-based spec):
#   1-5 order, 7-13 code, 15 billable, 17-76 short, 78- long
CODE = slice(6, 13)
BILLABLE = slice(14, 15)
SHORT = slice(16, 76)
LONG = slice(77, None)


def download(year: int) -> bytes:
    os.makedirs(OUT_DIR, exist_ok=True)
    cache = os.path.join(OUT_DIR, "icd10cm_%d.zip" % year)
    if os.path.exists(cache) and os.path.getsize(cache) > 0:
        print("cached ZIP:", cache)
        return open(cache, "rb").read()
    url = BASE.format(year=year)
    print("downloading", url)
    req = urllib.request.Request(url, headers={"User-Agent": "biobtree/icd10-prepare"})
    with urllib.request.urlopen(req, timeout=120) as r:
        data = r.read()
    with open(cache, "wb") as f:
        f.write(data)
    print("saved", cache, "(%d bytes)" % len(data))
    return data


def order_member(zf: zipfile.ZipFile, year: int) -> str:
    want = "icd10cm_order_%d.txt" % year
    for name in zf.namelist():
        if name.endswith(want):
            return name
    # addenda-only releases can ship a differently-numbered order file
    for name in zf.namelist():
        if "icd10cm_order_" in name and name.endswith(".txt"):
            return name
    raise SystemExit("no icd10cm_order_%d.txt in ZIP; members: %s" % (year, zf.namelist()))


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--year", type=int, default=2027,
                    help="ICD-10-CM fiscal year (default 2027, the FY27 release)")
    args = ap.parse_args()

    data = download(args.year)
    zf = zipfile.ZipFile(io.BytesIO(data))
    member = order_member(zf, args.year)
    raw = zf.read(member).decode("utf-8", "replace")

    out_path = os.path.join(OUT_DIR, "icd10cm_order.tsv.gz")
    n = 0
    with gzip.open(out_path, "wt", encoding="utf-8", newline="") as out:
        for line in raw.splitlines():
            if len(line) < 17:
                continue
            code = line[CODE].strip()
            if not code:
                continue
            billable = line[BILLABLE].strip() or "0"
            short = line[SHORT].strip()
            long = line[LONG].strip()
            out.write("%s\t%s\t%s\t%s\n" % (code, billable, short, long))
            n += 1
    print("wrote %s (%d rows)" % (out_path, n))
    return 0


if __name__ == "__main__":
    sys.exit(main())
