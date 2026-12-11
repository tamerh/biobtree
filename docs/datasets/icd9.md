# ICD-9-CM

## Overview

ICD-9-CM **diagnosis** codes (CMS v32, effective 2014-10-01, frozen since the
US transition to ICD-10). Keyed by the conventional dotted form (`001.0`,
`E800.0`, `V10.3`); the CMS compact form (`0010`, `E8000`, `V103`) is a text
alias. The 2018 General Equivalence Mappings (GEM) link each code to ICD-10-CM.

- **Dataset ID**: `765` (id already reserved as an xref target)
- **Federation**: `main`
- **Source**: CMS `icd-9-cm-v32-master-descriptions.zip` and
  `2018-icd-10-cm-general-equivalence-mappings.zip`
- **License**: US government work — **public domain**
- **Prepare**: `python3 src/scripts/icd9/icd9_prepare.py`
  (`raw_data/icd9/icd9cm_dx.tsv.gz`, `raw_data/icd9/icd9cm_gem.tsv.gz`)

## What is stored

| field | meaning |
|---|---|
| `code` | canonical dotted code (`001.0`) — entry key |
| `code_compact` | CMS form (`0010`) |
| `description` | long title |
| `short_description` | abbreviated title |
| `parent_code` | code with its last character removed (`001.0 → 001`) |

14,567 diagnosis codes (E- and V-codes included; **procedure codes are not
ingested**).

## ICD-10-CM crosswalk

24,860 GEM diagnosis mappings become `icd9 → icd10cm` xrefs:

- `relationship` = `exact` or `approximate` (GEM flag 1 = approximate)
- `evidence` = the five GEM indicator characters
  (approximate, no-map, combination, scenario, choice-list)
- targets absent from the ICD-10-CM table are filtered (no dangling edges)

Disease links come from MONDO (`ICD9:` xrefs) and other ontologies that
already reference ICD-9 codes; they resolve against this dataset.

## Access

```
/ws/entry/?i=001.0&s=icd9
/ws/?i=0010                    # alias -> 001.0
001.0 >>icd9>>icd10cm          # GEM crosswalk
001.0 >>icd9>>mondo            # diseases (from MONDO xrefs)
```

Lite/compact schema: `id|code|description`.

## Limitations

- Frozen: no codes after FY2015; use `icd10cm` for current coding.
- Diagnoses only (no ICD-9 procedure/volume-3 codes).
- GEM mappings are the 2018 final release and are not a clinical crosswalk:
  approximate mappings must be treated as candidates, not equivalence.
