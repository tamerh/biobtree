# ICD-10-CM

## Overview

The ICD-10-CM diagnosis code table: one entry per code, keyed by the conventional
dotted form (`E11.9`), with the undotted order-file form (`E119`) stored as a
text-search alias so registry/UKB-style queries resolve to the same entry.

- **Dataset ID**: `766` (the id was already reserved as an xref target)
- **Federation**: `main`
- **Source**: CMS/CDC `icd10cm_order_YYYY.txt` (FY2027 release in the current build)
- **License**: US government work — **public domain**
- **Prepare**: `python3 src/scripts/icd10/icd10_prepare.py --year 2027`
  (downloads the CMS ZIP once, writes `raw_data/icd10/icd10cm_order.tsv.gz`)

## What is stored

| field | meaning |
|---|---|
| `code` | canonical dotted code (`E11.9`) — also the entry key |
| `code_compact` | order-file form (`E119`) |
| `description` | long CMS description |
| `short_description` | short CMS description |
| `billable` | true for HIPAA-billable codes (74,879) |
| `header` | true for non-billable category rows (23,524) |
| `parent_code` | code with its last character removed, trailing dot trimmed (`E11.9 → E11`, `A00.0 → A00`) |

Rows with `billable=0` are kept because they are valid category codes and some
ontologies cross-reference them.

## Disease links (free, from existing data)

The dataset is also an xref target, so the code↔disease edges come from sources
biotree already ingests:

- **MONDO** `ICD10CM:` xrefs — ~2,082 `equivalent_to`, 19 `related_to`
- **Orphanet** `ICD-10` external references — ~2,060 codes, with
  `relationship="exact"` (605 refs) or `relationship="attributed"` (Orphanet-
  assigned code)

Only codes present in the CMS table are emitted (WHO-only ranges such as
`A00-A09` are skipped), so no dangling targets. Coverage: **~3,458 codes** link
to at least one disease; the rest are lookup-only.

## Access

```
/ws/entry/?i=E11.9&s=icd10cm
/ws/?i=E119                    # alias resolves to E11.9
E11.9 >>icd10cm>>mondo         # diseases for a code
MONDO:0005148 >>mondo>>icd10cm # codes for a disease
```

Lite/compact schema: `id|code|description|billable`.

## Limitations

- **ICD-10-WHO is not ingested** (WHO license is NC-SA; Orphanet WHO ranges are
  filtered out). The reserved target id `767` remains unused.
- **ICD-11 is not ingested**: WHO publishes ICD-11 under CC BY-ND 4.0, whose
  no-derivatives clause is incompatible with a queryable code→label table. The
  reserved target id `768` stays a passive xref target, so MONDO
  `icd11.foundation:` links still resolve at icd.who.int but are not local entries.
- **Phecode mapping is not ingested**: PhecodeX ships ICD→phecode maps but the
  repository declares no license, so it is blocked until the authors clarify.
- ICD-10-CM is a US clinical modification; it is not a substitute for the WHO
  classification in non-US contexts.
- No chapter/block attribute yet; the parent chain plus the three-character
  category gives the hierarchy.
