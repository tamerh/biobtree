#!/usr/bin/env python3
"""
Prepare ICD-9-CM diagnosis codes and the 2018 GEM crosswalk for biotree.

Two CMS/CDC files (US government work, public domain), both frozen (ICD-9-CM
has not changed since 2014; the GEMs were last published for 2018):

  1. CMS32 master descriptions (v32, effective 2014-10-01)
       CMS32_DESC_LONG_DX.txt / CMS32_DESC_SHORT_DX.txt
  2. 2018 General Equivalence Mappings, diagnosis side
       2018_I9gem.txt

Outputs under raw_data/icd9/:
  icd9cm_dx.tsv.gz   code<TAB>long<TAB>short
  icd9cm_gem.tsv.gz  icd9<TAB>icd10<TAB>flags      (flags: 5 GEM indicator chars,
                                                    first = approximate 0/1)

Codes are kept in the CMS form (no dot); the Go parser inserts the
conventional dot and derives parents.

Usage (from the repo root):
    python3 src/scripts/icd9/icd9_prepare.py
Requires: only the Python standard library.
"""
import gzip
import io
import os
import sys
import urllib.request
import zipfile

OUT_DIR = os.path.join("raw_data", "icd9")
DESC_URL = ("https://www.cms.gov/medicare/coding/icd9providerdiagnosticcodes/"
            "downloads/icd-9-cm-v32-master-descriptions.zip")
GEM_URL = ("https://www.cms.gov/medicare/coding/icd10/downloads/"
           "2018-icd-10-cm-general-equivalence-mappings.zip")
UA = {"User-Agent": "biobtree/icd9-prepare"}


def fetch(url: str, name: str) -> bytes:
    os.makedirs(OUT_DIR, exist_ok=True)
    cache = os.path.join(OUT_DIR, name)
    if os.path.exists(cache) and os.path.getsize(cache) > 0:
        print("cached", cache)
        return open(cache, "rb").read()
    print("downloading", url)
    with urllib.request.urlopen(urllib.request.Request(url, headers=UA), timeout=120) as r:
        data = r.read()
    with open(cache, "wb") as f:
        f.write(data)
    print("saved", cache, len(data), "bytes")
    return data


def read_desc(zf: zipfile.ZipFile, member: str) -> dict:
    out = {}
    for line in zf.read(member).decode("latin-1").splitlines():
        if len(line) < 7:
            continue
        code = line[:6].strip()
        desc = line[6:].strip()
        if code:
            out[code] = desc
    return out


def main() -> int:
    dz = zipfile.ZipFile(io.BytesIO(fetch(DESC_URL, "icd-9-cm-v32-master-descriptions.zip")))
    long_desc = read_desc(dz, "CMS32_DESC_LONG_DX.txt")
    short_desc = read_desc(dz, "CMS32_DESC_SHORT_DX.txt")
    print("diagnosis codes:", len(long_desc))

    out = os.path.join(OUT_DIR, "icd9cm_dx.tsv.gz")
    with gzip.open(out, "wt", encoding="utf-8") as f:
        for code in sorted(long_desc):
            f.write("%s\t%s\t%s\n" % (code, long_desc[code], short_desc.get(code, "")))
    print("wrote", out)

    gz = zipfile.ZipFile(io.BytesIO(fetch(GEM_URL, "2018-icd-10-cm-general-equivalence-mappings.zip")))
    raw = gz.read("2018_I9gem.txt").decode("latin-1")
    n = 0
    gem_out = os.path.join(OUT_DIR, "icd9cm_gem.tsv.gz")
    with gzip.open(gem_out, "wt", encoding="utf-8") as f:
        for line in raw.splitlines():
            if len(line) < 19:
                continue
            src = line[0:6].strip()
            tgt = line[6:14].strip()
            flags = line[14:19].strip()
            if not src or not tgt:
                continue
            f.write("%s\t%s\t%s\n" % (src, tgt, flags))
            n += 1
    print("wrote", gem_out, "(%d mappings)" % n)
    return 0


if __name__ == "__main__":
    sys.exit(main())
