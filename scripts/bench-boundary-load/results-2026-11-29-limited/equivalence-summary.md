# Equivalence after loading every country (task 4.3)

5783 of 16705 events changed label.

| changed events | category |
|---|---|
| 2672 | same country (Cameroon), state <null> -> named |
| 1048 | same country (Niger), state <null> -> named |
| 727 | same country (Benin), state <null> -> named |
| 333 | same country (Togo), state <null> -> named |
| 312 | Cote d'Ivoire renamed Côte d'Ivoire (the manifest's name; 000012 had the unaccented form) |
| 237 | same country (Chad), state <null> -> named |
| 228 | same country (Burkina Faso), state <null> -> named |
| 81 | <null> -> Central African Republic |
| 79 | same country (Ghana), state Northern East -> North East |
| 8 | Cameroon -> <null> |
| 6 | Burkina Faso -> <null> |
| 6 | <null> -> Benin |
| 6 | <null> -> Niger |
| 5 | <null> -> Cameroon |
| 5 | Cameroon -> Chad |
| 5 | Benin -> <null> |
| 4 | Nigeria -> Cameroon |
| 4 | Nigeria -> Benin |
| 3 | <null> -> Côte d'Ivoire |
| 3 | <null> -> Burkina Faso |
| 2 | Ghana -> Togo |
| 2 | Ghana -> Côte d'Ivoire |
| 1 | Nigeria -> Niger |
| 1 | Nigeria -> Chad |
| 1 | Burkina Faso -> Togo |
| 1 | Chad -> <null> |
| 1 | <null> -> Chad |
| 1 | Benin -> Togo |
| 1 | Burkina Faso -> Côte d'Ivoire |

## Every event whose country changed

`real` is an ingested EONET event, `probe` one of equivalence-probes.sql's. Touched units are every ADM1 (code:name:area) and ADM0 its geometry intersects after the load, smallest first; the trigger takes the smallest ADM1, else the smallest ADM0. No unit touched means the point is in no country's file.

| kind | source_id | type | lon, lat | before | after | ADM1 touched | ADM0 touched |
|---|---|---|---|---|---|---|---|
| real | EONET_26546 | Point | 2.3064, 11.7104 | <null> / <null> | Benin / Alibori | BJ:Alibori:26906km2 | BJ |
| real | EONET_26656 | Point | 2.1873, 11.5975 | <null> / <null> | Burkina Faso / Tapoa | BF:Tapoa:15345km2 BJ:Alibori:26906km2 | BJ BF |
| probe | EQV_GH_-0.7_11 | Point | -0.7000, 11.0000 | Burkina Faso / <null> | <null> / <null> | - | - |
| probe | EQV_GH_-1.4_11 | Point | -1.4000, 11.0000 | Burkina Faso / <null> | <null> / <null> | - | - |
| probe | EQV_GH_-1_11 | Point | -1.0000, 11.0000 | Burkina Faso / <null> | <null> / <null> | - | - |
| probe | EQV_GH_-2.7_9.5 | Point | -2.7000, 9.5000 | <null> / <null> | Burkina Faso / Djoro | BF:Djoro:16513km2 | BF |
| probe | EQV_GH_-2.8_10.4 | Point | -2.8000, 10.4000 | <null> / <null> | Burkina Faso / Djoro | BF:Djoro:16513km2 | BF |
| probe | EQV_GH_-2.9_5.1 | Point | -2.9000, 5.1000 | Ghana / Western | Côte d'Ivoire / Sud-Comoe | CI:Sud-Comoe:7075km2 GH:Western:14258km2 | GH CI |
| probe | EQV_GH_-3.1_9.8 | Point | -3.1000, 9.8000 | Burkina Faso / <null> | Côte d'Ivoire / Bounkani | CI:Bounkani:22078km2 | CI |
| probe | EQV_GH_-3.2_5.2 | Point | -3.2000, 5.2000 | <null> / <null> | Côte d'Ivoire / Sud-Comoe | CI:Sud-Comoe:7075km2 | CI |
| probe | EQV_GH_-3.2_5.3 | Point | -3.2000, 5.3000 | <null> / <null> | Côte d'Ivoire / Sud-Comoe | CI:Sud-Comoe:7075km2 | CI |
| probe | EQV_GH_-3.2_9.9 | Point | -3.2000, 9.9000 | <null> / <null> | Côte d'Ivoire / Bounkani | CI:Bounkani:22078km2 | CI |
| probe | EQV_GH_-3_5.1 | Point | -3.0000, 5.1000 | Ghana / Western | Côte d'Ivoire / Sud-Comoe | CI:Sud-Comoe:7075km2 GH:Western:14258km2 | GH CI |
| probe | EQV_GH_0.2_10.4 | Point | 0.2000, 10.4000 | Ghana / Northern East | Togo / Savanes | TG:Savanes:8560km2 GH:North East:9075km2 | TG GH |
| probe | EQV_GH_0.5_11 | Point | 0.5000, 11.0000 | Burkina Faso / <null> | Togo / Savanes | TG:Savanes:8560km2 | TG |
| probe | EQV_GH_0.7_11 | Point | 0.7000, 11.0000 | Burkina Faso / <null> | <null> / <null> | - | - |
| probe | EQV_GH_0.8_11 | Point | 0.8000, 11.0000 | Burkina Faso / <null> | <null> / <null> | - | - |
| probe | EQV_GH_0.8_6.4 | Point | 0.8000, 6.4000 | Ghana / Volta | Togo / Maritime | TG:Maritime:6383km2 GH:Volta:9825km2 | TG GH |
| probe | EQV_GH_0.9_10.3 | Point | 0.9000, 10.3000 | <null> / <null> | Benin / Atacora | BJ:Atacora:20727km2 | BJ |
| probe | EQV_GH_0.9_11 | Point | 0.9000, 11.0000 | Burkina Faso / <null> | <null> / <null> | - | - |
| probe | EQV_GH_1.2_10.1 | Point | 1.2000, 10.1000 | Benin / <null> | Togo / Kara | TG:Kara:11771km2 BJ:Atacora:20727km2 | TG BJ |
| probe | EQV_NG_10.4_13.3 | Point | 10.4000, 13.3000 | <null> / <null> | Niger / Zinder | NE:Zinder:146662km2 | NE |
| probe | EQV_NG_10.5_13.3 | Point | 10.5000, 13.3000 | <null> / <null> | Niger / Zinder | NE:Zinder:146662km2 | NE |
| probe | EQV_NG_11.7_13.3 | Point | 11.7000, 13.3000 | <null> / <null> | Niger / Diffa | NE:Diffa:147736km2 | NE |
| probe | EQV_NG_11.9_7.4 | Point | 11.9000, 7.4000 | Cameroon / <null> | <null> / <null> | - | - |
| probe | EQV_NG_12.8_8.9 | Point | 12.8000, 8.9000 | Cameroon / <null> | <null> / <null> | - | - |
| probe | EQV_NG_12.9_9.1 | Point | 12.9000, 9.1000 | <null> / <null> | Cameroon / North | CM:North:66156km2 | CM |
| probe | EQV_NG_13.5_10.3 | Point | 13.5000, 10.3000 | Nigeria / Adamawa | Cameroon / Far-North | CM:Far-North:34161km2 NG:Adamawa:37822km2 | CM NG |
| probe | EQV_NG_13.6_10.7 | Point | 13.6000, 10.7000 | Cameroon / <null> | <null> / <null> | - | - |
| probe | EQV_NG_13.7_10.9 | Point | 13.7000, 10.9000 | Cameroon / <null> | <null> / <null> | - | - |
| probe | EQV_NG_14.1_9.8 | Point | 14.1000, 9.8000 | <null> / <null> | Chad / MAYO KEBBI OUEST | TD:MAYO KEBBI OUEST:12521km2 CM:North:66156km2 | CM TD |
| probe | EQV_NG_14.3_10 | Point | 14.3000, 10.0000 | Cameroon / <null> | Chad / MAYO KEBBI OUEST | TD:MAYO KEBBI OUEST:12521km2 | TD |
| probe | EQV_NG_14.4_10 | Point | 14.4000, 10.0000 | Cameroon / <null> | Chad / MAYO KEBBI OUEST | TD:MAYO KEBBI OUEST:12521km2 | TD |
| probe | EQV_NG_14.5_10 | Point | 14.5000, 10.0000 | <null> / <null> | Cameroon / Far-North | CM:Far-North:34161km2 | CM |
| probe | EQV_NG_14.5_6 | Point | 14.5000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.5_6.1 | Point | 14.5000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.6_11.5 | Point | 14.6000, 11.5000 | Cameroon / <null> | <null> / <null> | - | - |
| probe | EQV_NG_14.6_5.3 | Point | 14.6000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.6_5.6 | Point | 14.6000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.6_6 | Point | 14.6000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.6_6.1 | Point | 14.6000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.6_6.2 | Point | 14.6000, 6.2000 | <null> / <null> | Cameroon / Adamawa | CM:Adamawa:63994km2 | CM |
| probe | EQV_NG_14.7_5 | Point | 14.7000, 5.0000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_14.7_5.1 | Point | 14.7000, 5.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_5.2 | Point | 14.7000, 5.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_5.3 | Point | 14.7000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_5.4 | Point | 14.7000, 5.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_5.5 | Point | 14.7000, 5.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_5.6 | Point | 14.7000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_5.7 | Point | 14.7000, 5.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_5.8 | Point | 14.7000, 5.8000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_5.9 | Point | 14.7000, 5.9000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_6 | Point | 14.7000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_6.1 | Point | 14.7000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_6.2 | Point | 14.7000, 6.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.7_8.9 | Point | 14.7000, 8.9000 | <null> / <null> | Cameroon / North | CM:North:66156km2 | CM |
| probe | EQV_NG_14.8_4.6 | Point | 14.8000, 4.6000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13737km2 | CF |
| probe | EQV_NG_14.8_4.7 | Point | 14.8000, 4.7000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13737km2 | CF |
| probe | EQV_NG_14.8_4.8 | Point | 14.8000, 4.8000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_14.8_4.9 | Point | 14.8000, 4.9000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_14.8_5 | Point | 14.8000, 5.0000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_14.8_5.1 | Point | 14.8000, 5.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_5.2 | Point | 14.8000, 5.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_5.3 | Point | 14.8000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_5.4 | Point | 14.8000, 5.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_5.5 | Point | 14.8000, 5.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_5.6 | Point | 14.8000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_5.7 | Point | 14.8000, 5.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_5.8 | Point | 14.8000, 5.8000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_5.9 | Point | 14.8000, 5.9000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_6 | Point | 14.8000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_6.1 | Point | 14.8000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_6.2 | Point | 14.8000, 6.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.8_6.3 | Point | 14.8000, 6.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_12.2 | Point | 14.9000, 12.2000 | Cameroon / <null> | Chad / HADJER LAMIS | TD:HADJER LAMIS:30679km2 | TD |
| probe | EQV_NG_14.9_12.3 | Point | 14.9000, 12.3000 | Cameroon / <null> | Chad / HADJER LAMIS | TD:HADJER LAMIS:30679km2 | TD |
| probe | EQV_NG_14.9_4.5 | Point | 14.9000, 4.5000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13737km2 | CF |
| probe | EQV_NG_14.9_4.6 | Point | 14.9000, 4.6000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13737km2 | CF |
| probe | EQV_NG_14.9_4.7 | Point | 14.9000, 4.7000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_14.9_4.8 | Point | 14.9000, 4.8000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_14.9_4.9 | Point | 14.9000, 4.9000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_14.9_5 | Point | 14.9000, 5.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_5.1 | Point | 14.9000, 5.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_5.2 | Point | 14.9000, 5.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_5.3 | Point | 14.9000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_5.4 | Point | 14.9000, 5.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_5.5 | Point | 14.9000, 5.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_5.6 | Point | 14.9000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_5.7 | Point | 14.9000, 5.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_5.8 | Point | 14.9000, 5.8000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_5.9 | Point | 14.9000, 5.9000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_6 | Point | 14.9000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_6.1 | Point | 14.9000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_6.2 | Point | 14.9000, 6.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_6.3 | Point | 14.9000, 6.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_6.4 | Point | 14.9000, 6.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_6.5 | Point | 14.9000, 6.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_14.9_6.6 | Point | 14.9000, 6.6000 | Cameroon / <null> | <null> / <null> | - | - |
| probe | EQV_NG_14.9_8.8 | Point | 14.9000, 8.8000 | <null> / <null> | Cameroon / North | CM:North:66156km2 | CM |
| probe | EQV_NG_14_13.2 | Point | 14.0000, 13.2000 | Chad / <null> | <null> / <null> | - | - |
| probe | EQV_NG_15_4.5 | Point | 15.0000, 4.5000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13737km2 | CF |
| probe | EQV_NG_15_4.6 | Point | 15.0000, 4.6000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13737km2 | CF |
| probe | EQV_NG_15_4.7 | Point | 15.0000, 4.7000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_15_4.8 | Point | 15.0000, 4.8000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_15_4.9 | Point | 15.0000, 4.9000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15736km2 | CF |
| probe | EQV_NG_15_5 | Point | 15.0000, 5.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_5.1 | Point | 15.0000, 5.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_5.2 | Point | 15.0000, 5.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_5.3 | Point | 15.0000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_5.4 | Point | 15.0000, 5.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_5.5 | Point | 15.0000, 5.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_5.6 | Point | 15.0000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_5.7 | Point | 15.0000, 5.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_5.8 | Point | 15.0000, 5.8000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_5.9 | Point | 15.0000, 5.9000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_6 | Point | 15.0000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_6.1 | Point | 15.0000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_6.2 | Point | 15.0000, 6.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_6.3 | Point | 15.0000, 6.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_6.4 | Point | 15.0000, 6.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_6.5 | Point | 15.0000, 6.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_6.6 | Point | 15.0000, 6.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_15_6.7 | Point | 15.0000, 6.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27200km2 | CF |
| probe | EQV_NG_2.1_6.3 | Point | 2.1000, 6.3000 | Benin / <null> | <null> / <null> | - | - |
| probe | EQV_NG_2.2_11.6 | Point | 2.2000, 11.6000 | <null> / <null> | Benin / Alibori | BJ:Alibori:26906km2 | BJ |
| probe | EQV_NG_2.2_6.3 | Point | 2.2000, 6.3000 | Benin / <null> | <null> / <null> | - | - |
| probe | EQV_NG_2.4_11.8 | Point | 2.4000, 11.8000 | <null> / <null> | Benin / Alibori | BJ:Alibori:26906km2 | BJ |
| probe | EQV_NG_2.4_12.1 | Point | 2.4000, 12.1000 | <null> / <null> | Niger / Tillabéri | NE:Tillabéri:90312km2 | NE |
| probe | EQV_NG_2.7_12.3 | Point | 2.7000, 12.3000 | Benin / <null> | <null> / <null> | - | - |
| probe | EQV_NG_2.8_12.4 | Point | 2.8000, 12.4000 | Benin / <null> | <null> / <null> | - | - |
| probe | EQV_NG_3.5_11.3 | Point | 3.5000, 11.3000 | Nigeria / Kebbi | Benin / Alibori | BJ:Alibori:26906km2 NG:Kebbi:36597km2 | BJ NG |
| probe | EQV_NG_3.5_11.5 | Point | 3.5000, 11.5000 | Benin / <null> | <null> / <null> | - | - |
| probe | EQV_NG_3.6_11.2 | Point | 3.6000, 11.2000 | Nigeria / Kebbi | Benin / Alibori | BJ:Alibori:26906km2 NG:Kebbi:36597km2 | BJ NG |
| probe | EQV_NG_3.6_11.7 | Point | 3.6000, 11.7000 | Nigeria / Kebbi | Benin / Alibori | BJ:Alibori:26906km2 NG:Kebbi:36597km2 | BJ NG |
| probe | EQV_NG_3.7_11.1 | Point | 3.7000, 11.1000 | <null> / <null> | Benin / Alibori | BJ:Alibori:26906km2 | BJ |
| probe | EQV_NG_3.8_10.7 | Point | 3.8000, 10.7000 | <null> / <null> | Benin / Alibori | BJ:Alibori:26906km2 | BJ |
| probe | EQV_NG_8.1_13.3 | Point | 8.1000, 13.3000 | <null> / <null> | Niger / Maradi | NE:Maradi:39349km2 | NE |
| probe | EQV_NG_8.7_4.6 | Point | 8.7000, 4.6000 | Cameroon / <null> | <null> / <null> | - | - |
| probe | EQV_NG_8.8_12.9 | Point | 8.8000, 12.9000 | <null> / <null> | Niger / Zinder | NE:Zinder:146662km2 | NE |
| probe | EQV_NG_8.9_5.6 | Point | 8.9000, 5.6000 | Cameroon / <null> | <null> / <null> | - | - |
| probe | EQV_NG_9.9_6.8 | Point | 9.9000, 6.8000 | Nigeria / Taraba | Cameroon / North-West | CM:North-West:17418km2 NG:Taraba:58546km2 | CM NG |
| probe | EQV_POLY_10.0_7.0 | Polygon | 10.1500, 7.1500 | Nigeria / Taraba | Cameroon / North-West | CM:North-West:17418km2 NG:Taraba:58546km2 | CM NG |
| probe | EQV_POLY_14.0_10.0 | Polygon | 14.1500, 10.1500 | Cameroon / <null> | Chad / MAYO KEBBI OUEST | TD:MAYO KEBBI OUEST:12521km2 CM:Far-North:34161km2 CM:North:66156km2 | CM TD |
| probe | EQV_POLY_14.0_11.0 | Polygon | 14.1500, 11.1500 | Nigeria / Borno | Cameroon / Far-North | CM:Far-North:34161km2 NG:Borno:72157km2 | CM NG |
| probe | EQV_POLY_14.0_13.0 | Polygon | 14.1500, 13.1500 | Nigeria / Borno | Chad / LAC | TD:LAC:19779km2 CM:Far-North:34161km2 NG:Borno:72157km2 | CM NG TD |
| probe | EQV_POLY_3.0_9.0 | Polygon | 3.1500, 9.1500 | Nigeria / Kwara | Benin / Borgou | BJ:Borgou:25602km2 NG:Kwara:33644km2 | BJ NG |
| probe | EQV_POLY_4.0_13.0 | Polygon | 4.1500, 13.1500 | Nigeria / Sokoto | Niger / Dosso | NE:Dosso:31413km2 NG:Sokoto:32153km2 NG:Kebbi:36597km2 | NG NE |

## Events that lost their country: distance to the nearest country outlines

From lost-country.tsv (run.sh). The distances are measured; whether a point is on land or water is **not** (there is no land mask in this bench), so any land/water reading of these rows is unverified.

| source_id | lon, lat | nearest outlines |
|---|---|---|
| EQV_GH_-0.7_11 | -0.7000, 11.0000 | BF 76m, GH 189m, TG 62069m |
| EQV_GH_0.7_11 | 0.7000, 11.0000 | BF 135m, TG 266m, BJ 22437m |
| EQV_GH_0.8_11 | 0.8000, 11.0000 | BF 126m, TG 358m, BJ 11971m |
| EQV_GH_0.9_11 | 0.9000, 11.0000 | BF 117m, TG 314m, BJ 1384m |
| EQV_GH_-1_11 | -1.0000, 11.0000 | GH 16m, BF 59m, TG 94458m |
| EQV_GH_-1.4_11 | -1.4000, 11.0000 | BF 141m, GH 439m, TG 137931m |
| EQV_NG_11.9_7.4 | 11.9000, 7.4000 | CM 2030m, NG 2130m, CF 314827m |
| EQV_NG_12.8_8.9 | 12.8000, 8.9000 | NG 646m, CM 1276m, TD 153637m |
| EQV_NG_13.6_10.7 | 13.6000, 10.7000 | CM 216m, NG 900m, TD 102487m |
| EQV_NG_13.7_10.9 | 13.7000, 10.9000 | NG 1147m, CM 2244m, TD 114352m |
| EQV_NG_14_13.2 | 14.0000, 13.2000 | NG 332m, TD 785m, CM 15755m |
| EQV_NG_14.6_11.5 | 14.6000, 11.5000 | CM 128m, NG 1390m, TD 51339m |
| EQV_NG_14.9_6.6 | 14.9000, 6.6000 | CM 24m, CF 288m, TD 121975m |
| EQV_NG_2.1_6.3 | 2.1000, 6.3000 | BJ 1026m, TG 32398m, NG 67307m |
| EQV_NG_2.2_6.3 | 2.2000, 6.3000 | BJ 2440m, TG 43455m, NG 56337m |
| EQV_NG_2.7_12.3 | 2.7000, 12.3000 | NE 345m, BJ 362m, BF 47945m |
| EQV_NG_2.8_12.4 | 2.8000, 12.4000 | BJ 806m, NE 1974m, BF 56836m |
| EQV_NG_3.5_11.5 | 3.5000, 11.5000 | BJ 447m, NG 2064m, NE 24618m |
| EQV_NG_8.7_4.6 | 8.7000, 4.6000 | CM 183m, NG 22309m, GQ 89721m |
| EQV_NG_8.9_5.6 | 8.9000, 5.6000 | NG 507m, CM 1149m, GQ 201342m |
