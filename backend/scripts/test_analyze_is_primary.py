import contextlib
import csv
import io
import json
import sqlite3
import tempfile
import unittest
from normalize_association_columns import normalize_association_columns
from unittest.mock import patch
from pathlib import Path

from analyze_is_primary import (apply_title_audit_output, correct_output, find_matches, find_title_matches,
                                fingerprint, identity, matching_name_key, name_key, refine_separator_output,
                                prune_confirmed_output, read_analysis_items, refine_title_output, review_output, scan, sync_confirmed_output, title_codes, upgrade_output)


@contextlib.contextmanager
def connect(path):
    with contextlib.closing(sqlite3.connect(path)) as db, db:
        yield db


def item(id, base, name, category, **overrides):
    row = dict(id=id, base=base, name=name, category=category,
               subcategory='', date='2020-01-01', tag='', title='', isPrimary=1)
    row.update(overrides)
    return row


class MatchingTests(unittest.TestCase):
    def test_studio_prefix_case_separators_and_release_date_offset(self):
        pairs = find_matches([
            item(1, 'javfree', '１ＰＯＮＤＯ-010120_001-HD', '1pondo', date='2020-01-03'),
            item(2, '1pondo', '010120_001', '1pondo'),
        ])
        self.assertEqual(pairs[0]['decision'], 'confirmed')
        self.assertEqual(pairs[0]['evidence']['date_delta_days'], 2)

    def test_identical_numeric_codes_in_different_studios_need_review(self):
        pairs = find_matches([
            item(1, 'avsox', '010120_001', '1pondo'),
            item(2, 'caribbeancom', '010120_001', 'caribbeancom'),
        ])
        self.assertEqual(pairs[0]['decision'], 'uncertain')

    def test_different_complete_codes_do_not_match_similar_titles(self):
        pairs = find_matches([
            item(1, 'javfree', 'FC2-PPV-1234567', 'fc2', title='Same performer title', tag=';performer;'),
            item(2, 'hhd800', 'FC2-PPV-1234568', 'fc2', title='Same performer title', tag=';performer;'),
        ])
        self.assertEqual(pairs, [])

    def test_fc2_and_heyzo_keep_leading_zeros(self):
        pairs = find_matches([
            item(1, 'javfree', 'FC2_PPV_0123456', 'fc2'),
            item(2, 'hhd800', 'fc2-ppv-0123456', 'fc2'),
            item(3, 'avsox', 'HEYZO-0271', 'heyzo', date='1970-01-01'),
            item(4, 'heyzo', 'heyzo-0271', 'heyzo'),
            item(5, 'heyzo', 'heyzo-271', 'heyzo'),
        ])
        self.assertEqual({(p['target_id'], p['reference_id'], p['decision']) for p in pairs},
                         {(1, 2, 'confirmed'), (3, 4, 'confirmed')})
        self.assertIsNone(pairs[1]['evidence']['date_delta_days'])

    def test_metadata_conflict_missing_name_and_part_markers_need_review(self):
        for target in (
            item(1, 'javfree', 'heyzo-1044', '1pondo'),
            item(1, 'javfree', '', 'heyzo', subcategory='heyzo-1044'),
            item(1, 'javfree', 'heyzo-1044-part-2', 'heyzo'),
        ):
            with self.subTest(target=target):
                pairs = find_matches([target, item(2, 'heyzo', 'heyzo-1044', 'heyzo')])
                self.assertEqual(pairs[0]['decision'], 'uncertain')

    def test_multiple_references_need_review_and_aggregators_are_excluded(self):
        rows = [item(1, 'javfree', 'FC2-PPV-1234567', 'fc2'),
                item(2, 'avsox', 'FC2-PPV-1234567', 'fc2')]
        self.assertEqual(find_matches(rows), [])
        rows.extend([item(3, 'hhd800', 'FC2-PPV-1234567', 'fc2'),
                     item(4, 'another', 'FC2-PPV-1234567', 'fc2')])
        pairs = find_matches(rows)
        self.assertEqual(len(pairs), 4)
        self.assertTrue(all(p['decision']=='uncertain' for p in pairs))

    def test_text_only_candidates_remain_uncertain(self):
        pairs = find_matches([
            item(1, 'javfree', 'a-holiday-with-alice', 'virtualtaboo', title='Alice holiday'),
            item(2, 'virtualtaboo', 'holiday-with-alice', 'virtualtaboo', title='Alice holiday'),
        ])
        self.assertEqual(pairs[0]['decision'], 'uncertain')

    def test_incomplete_name_can_retrieve_title_code_without_auto_confirmation(self):
        pairs = find_matches([
            item(1, 'javfree', '011413', 'caribbeancom', date='2020-01-01',
                 title='カリビアンコム 011413-237'),
            item(2, 'caribbeancom', '011413-237', 'caribbeancom', date='2013-01-14',
                 title='Different release date, same code'),
        ])
        self.assertEqual(len(pairs), 1)
        self.assertEqual(pairs[0]['decision'], 'uncertain')
        self.assertEqual(pairs[0]['evidence']['target_title_code'], 'date:011413-237')

    def test_title_fallback_with_wrong_complete_name_and_wrong_existing_candidate(self):
        rows = [
            item(1,'javfree','1pondo-010120_999','1pondo',title='一本道 010120_001 Alice scene'),
            item(2,'1pondo','010120_001','1pondo',title='Alice scene'),
            item(3,'1pondo','010120_999','1pondo',title='Unrelated scene'),
        ]
        matches = {(m['target_id'],m['reference_id']):m for m in find_matches(rows)}
        self.assertIn((1,3),matches)
        recovered = matches[(1,2)]
        self.assertEqual(recovered['decision'],'uncertain')
        self.assertEqual(recovered['evidence']['match_basis'],'title_code')
        self.assertTrue(recovered['evidence']['name_title_code_disagreement'])

    def test_studio_date_segment_is_not_a_complete_catalog_number(self):
        target = item(1,'javfree','carib-030212','caribbeancom',title='カリビアンコム 030212-957')
        self.assertEqual(identity(target).code,'')
        match = find_matches([target,item(2,'caribbeancom','030212-957','caribbeancom')])[0]
        self.assertEqual(match['reference_id'],2)
        self.assertEqual(match['evidence']['matched_title_code'],'date:030212-957')
        self.assertEqual(match['evidence']['match_basis'],'title_code')

    def test_title_multi_number_and_cross_studio_collisions_remain_unconfirmed(self):
        target = item(1,'javfree','unknown','1pondo',title='一本道 010120_001 and 010220_002')
        references = [item(2,'1pondo','010120_001','1pondo'),item(3,'1pondo','010220_002','1pondo')]
        matches = find_title_matches([target,*references])
        self.assertEqual(len(matches),2)
        self.assertTrue(all(m['decision']=='uncertain' and m['evidence']['title_reference_count']==2 for m in matches))
        self.assertEqual(find_title_matches([target,item(4,'caribbeancom','010120-001','caribbeancom')]),[])
        self.assertEqual(find_title_matches([target,*references],{1}),[])

    def test_title_fallback_handles_repost_date_and_invalid_dates(self):
        for date in ('1970-01-01','', '2024-01-01'):
            target = item(2066,'javfree','022010','caribbeancom',date=date,
                          title='カリビアンコム 022010-302 scene',tag=';performer;')
            reference = item(137655,'caribbeancom','022010-302','caribbeancom',date='2010-02-20',title='scene',tag=';performer;')
            matches = find_title_matches([target,reference])
            self.assertEqual([(m['target_id'],m['reference_id']) for m in matches],[(2066,137655)])

    def test_rejected_scope_allows_aggregator_reference_without_self_links_or_reverse_primary(self):
        rows = [item(1,'javfree','1pondo-010120_001','1pondo',title='一本道 010120_001 Alice scene',tag=';Alice;'),
                item(2,'avsox','010120_001','1pondo',title='010120_001 Alice scene',tag=';Alice;')]
        self.assertEqual(find_title_matches(rows),[])
        pairs = {(m['target_id'],m['reference_id']):m for m in find_title_matches(rows,aggregator_target_ids={1,2})}
        self.assertEqual(set(pairs),{(1,2),(2,1)})
        self.assertTrue(pairs[(1,2)]['evidence']['primary_direction_valid'])
        self.assertFalse(pairs[(2,1)]['evidence']['primary_direction_valid'])
        self.assertEqual({(m['target_id'],m['reference_id']) for m in find_title_matches(rows,aggregator_target_ids={1})},{(1,2)})

    def test_series_title_can_recover_no5_but_not_no13(self):
        target = item(1,'javfree','no5','1pondo',title='一本道 Alice CLUB ONE No.5',tag=';Alice;')
        references = [item(2,'1pondo','070409_621','1pondo',title='CLUB ONE No.5',tag=';Alice;'),
                      item(3,'1pondo','110311_208','1pondo',title='CLUB ONE No.13',tag=';Alice;')]
        pairs = find_title_matches([target,*references])
        self.assertEqual([(m['target_id'],m['reference_id']) for m in pairs],[(1,2)])
        self.assertEqual(pairs[0]['evidence']['match_basis'],'title_text')

    def test_domain_suffix_is_not_a_catalog_code_but_tv_prefix_is_valid(self):
        for title in ('1pondo.tv 02/01up scene','https://example.com 12/25 scene'):
            self.assertEqual(title_codes(item(1,'javfree','unknown','1pondo',title=title)),[])
        self.assertEqual(title_codes(item(1,'javfree','unknown','tag',title='TV-02 scene')),['catalog:tv:02'])

    def test_already_secondary_items_are_not_exported_again(self):
        self.assertEqual(find_matches([
            item(1, 'javfree', 'heyzo-1044', 'heyzo', isPrimary=0),
            item(2, 'heyzo', 'heyzo-1044', 'heyzo'),
        ]), [])

    def test_media_labels_and_heyzo_hd_names_preserve_identity(self):
        pairs = find_matches([
            item(1, 'javfree', '010120_01-10mu', '10musume-avi'),
            item(2, '10musume', '010120_01', '10musume'),
            item(3, 'javfree', 'heyzo_hd_3550_full', 'heyzo'),
            item(4, 'heyzo', 'heyzo-3550', 'heyzo'),
        ])
        self.assertTrue(all(p['decision']=='confirmed' for p in pairs))
        self.assertEqual(len(pairs), 2)

    def test_premium_and_title_code_conflicts_are_not_auto_confirmed(self):
        for target in (
            item(1, 'javfree', 'caribpr-010120_001', 'caribbeancom', title='プレミアム 010120_001'),
            item(1, 'javfree', '010120_001', 'caribbeancom', title='プレミアム 010120_001'),
            item(1, 'javfree', 'carib-010120-001', 'caribbeancom', title='010120-002 different'),
        ):
            with self.subTest(target=target):
                reference_name = '010120_001' if '_' in target['name'] else '010120-001'
                pairs = find_matches([target, item(2, 'caribbeancom', reference_name, 'caribbeancom')])
                self.assertEqual(pairs[0]['decision'], 'uncertain')

    def test_underscore_and_hyphen_release_codes_are_distinct(self):
        for category in ('1pondo','caribbeancom'):
            target = item(1,'avsox','081017_002',category,title='081017_002 Same scene',tag=';Alice;')
            reference = item(2,'1pondo','081017-002',category,title='Same scene',tag=';Alice;')
            self.assertNotEqual(identity(target).code,identity(reference).code)
            self.assertNotEqual(matching_name_key(target['name']),matching_name_key(reference['name']))
            self.assertEqual(find_matches([target,reference]),[])

    def test_title_fallback_keeps_release_separator_and_selects_correct_reference(self):
        target = item(1,'javfree','unknown','1pondo',title='1pondo 081017_002 Alice scene')
        references = [item(2,'1pondo','081017_002','1pondo'),
                      item(3,'1pondo','081017-002','1pondo')]
        self.assertEqual(title_codes(target),['date:081017_002'])
        self.assertEqual([(m['target_id'],m['reference_id']) for m in find_title_matches([target,*references])],[(1,2)])

    def test_literal_title_can_recover_a_name_with_the_wrong_separator(self):
        target = item(1,'javfree','1pondo-081017-002','1pondo',title='1pondo 081017_002 Alice scene')
        reference = item(2,'1pondo','081017_002','1pondo',title='Alice scene')
        matches = find_matches([target,reference])
        self.assertEqual([(m['target_id'],m['reference_id'],m['decision']) for m in matches],[(1,2,'uncertain')])
        self.assertEqual(matches[0]['evidence']['matched_title_code'],'date:081017_002')
        self.assertTrue(matches[0]['evidence']['name_title_code_disagreement'])

    def test_name_match_is_not_created_by_removing_release_punctuation(self):
        target = item(1,'avsox','081017_002','1pondo')
        references = [item(2,'1pondo','081017_002','1pondo'),
                      item(3,'1pondo','081017-002','1pondo')]
        self.assertEqual([(m['reference_id'],m['decision']) for m in find_matches([target,*references])],[(2,'confirmed')])


class ExportTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.source = Path(self.temp.name)/'mydb.db'
        self.output = Path(self.temp.name)/'result.db'
        with connect(self.source) as db:
            db.execute('''CREATE TABLE "items" (
                id INTEGER PRIMARY KEY, base TEXT, name TEXT, category TEXT,
                subcategory TEXT, date TEXT, tag TEXT, title TEXT,
                isPrimary BOOLEAN DEFAULT 1, extra_blob BLOB, nullable TEXT
            )''')
            rows = [item(1, 'javfree', '1pondo-010120_001', '1pondo'),
                    item(2, '1pondo', '010120_001', '1pondo'),
                    item(3, 'avsox', '010120_001', '10musume')]
            for row in rows:
                db.execute('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)',
                           (*row.values(), b'\x00\xff', None))

    def run_scan(self):
        with contextlib.redirect_stdout(io.StringIO()):
            return scan(self.source, self.output)

    def test_association_column_normalization_preserves_shared_references_and_match_rows(self):
        with connect(self.source) as db:
            db.execute('CREATE TABLE items_reference(itemId INTEGER PRIMARY KEY REFERENCES items(id),referenceId INTEGER REFERENCES items(id))')
            db.execute('INSERT INTO items_reference VALUES(1,2),(3,2)')
            db.execute('CREATE TABLE items_match(itemId INTEGER,folder TEXT,isPrimary INTEGER)')
            db.execute("INSERT INTO items_match VALUES(1,'one',1),(1,'two',0),(999,'orphan',1)")
            db.execute('CREATE INDEX idx_folder_match_itemId ON items_match(itemId)')
        with connect(self.source) as db:
            normalize_association_columns(db)
            self.assertEqual(db.execute('SELECT item_id,reference_id FROM items_reference ORDER BY item_id').fetchall(),[(1,2),(3,2)])
            self.assertEqual(db.execute('SELECT item_id,folder FROM items_match ORDER BY rowid').fetchall(),[(1,'one'),(1,'two'),(999,'orphan')])
            self.assertNotIn('is_primary',[r[1] for r in db.execute('PRAGMA table_info(items_match)')])
            self.assertNotIn('isPrimary',[r[1] for r in db.execute('PRAGMA table_info(items_match)')])
            self.assertEqual(normalize_association_columns(db),[])

    def test_association_column_conflict_does_not_rename_other_columns(self):
        with connect(self.source) as db:
            db.execute('CREATE TABLE items_reference(itemId INTEGER,referenceId INTEGER)')
            db.execute('CREATE TABLE items_match(itemId INTEGER,item_id INTEGER)')
        with self.assertRaisesRegex(ValueError,'contains both'),connect(self.source) as db:
            normalize_association_columns(db)
        with connect(self.source) as db:
            self.assertEqual([r[1] for r in db.execute('PRAGMA table_info(items_reference)')],['itemId','referenceId'])

    def test_upgrade_renames_legacy_export_columns_and_preserves_matches(self):
        self.run_scan()
        with connect(self.output) as db:
            matches=db.execute('SELECT * FROM matches ORDER BY target_id').fetchall()
            db.execute('ALTER TABLE items_reference RENAME COLUMN item_id TO itemId')
            db.execute('ALTER TABLE items_reference RENAME COLUMN reference_id TO referenceId')
        with contextlib.redirect_stdout(io.StringIO()):
            upgrade_output(self.output)
        with connect(self.output) as db:
            self.assertEqual(db.execute('SELECT * FROM matches ORDER BY target_id').fetchall(),matches)
            self.assertEqual(db.execute('SELECT item_id,reference_id FROM items_reference ORDER BY item_id').fetchall(),[(1,2),(3,2)])
            self.assertEqual(dict(db.execute('SELECT key,value FROM run_metadata'))['output_schema_version'],'3')

    def test_scan_and_refinement_support_items_without_primary_column(self):
        with connect(self.source) as db:
            db.execute('ALTER TABLE items DROP COLUMN isPrimary')
            self.assertEqual({r['id']:r['isPrimary'] for r in read_analysis_items(db)}, {1:1,2:1,3:1})
            db.execute('CREATE TABLE items_reference(item_id INTEGER,reference_id INTEGER)')
            db.execute('INSERT INTO items_reference VALUES (3,2)')
            self.assertEqual({r['id']:r['isPrimary'] for r in read_analysis_items(db)}, {1:1,2:1,3:0})
        before = fingerprint(self.source)
        self.run_scan()
        with connect(self.output) as db:
            self.assertNotIn('isPrimary', [r[1] for r in db.execute('PRAGMA table_info(items)')])
            self.assertEqual(db.execute('SELECT item_id,reference_id FROM items_reference').fetchall(), [(1,2)])
            self.assertEqual({r['id']:r['isPrimary'] for r in read_analysis_items(db)}, {1:0,2:1})
        with contextlib.redirect_stdout(io.StringIO()):
            refine_separator_output(self.output)
        self.assertEqual(fingerprint(self.source), before)

    def legacy_separator_export(self, title):
        with connect(self.source) as db:
            db.execute('UPDATE items SET name=?,title=? WHERE id=1',('1pondo-010120-001',title))
        with patch('analyze_is_primary.date_code',side_effect=lambda match:'date:'+match.group(1)+':'+match.group(2)), \
             patch('analyze_is_primary.matching_name_key',side_effect=name_key):
            self.run_scan()

    def test_separator_refinement_rejects_legacy_false_confirmation_and_preserves_rows(self):
        self.legacy_separator_export('1pondo 010120-001')
        before=fingerprint(self.source)
        with connect(self.output) as db:
            original_items=db.execute('SELECT * FROM items ORDER BY id').fetchall()
            original_links=db.execute('SELECT * FROM items_reference ORDER BY item_id,reference_id').fetchall()
            original_match=db.execute('SELECT decision,evidence FROM matches WHERE target_id=1').fetchone()
        with contextlib.redirect_stdout(io.StringIO()):
            changes=refine_separator_output(self.output)
            repeated=refine_separator_output(self.output)
        self.assertEqual(changes['rejected_matches'],1)
        self.assertEqual(repeated['updated_evidence'],0)
        self.assertEqual(repeated['rejected_matches'],0)
        self.assertEqual(fingerprint(self.source),before)
        with connect(self.output) as db:
            self.assertEqual(db.execute('SELECT * FROM items ORDER BY id').fetchall(),original_items)
            self.assertEqual(db.execute('SELECT * FROM items_reference ORDER BY item_id,reference_id').fetchall(),original_links)
            row=db.execute('SELECT decision,proposed_isPrimary,evidence FROM matches WHERE target_id=1').fetchone()
            self.assertEqual(row[:2],('rejected',None))
            evidence=json.loads(row[2])
            self.assertFalse(evidence['normalized_name_equal'])
            self.assertEqual(evidence['separator_review']['previous_match']['evidence'],json.loads(original_match[1]))
            self.assertEqual(db.execute('PRAGMA foreign_key_check').fetchall(),[])
            self.assertTrue(Path(dict(db.execute('SELECT key,value FROM run_metadata'))['separator_review_backup_path']).exists())

    def test_separator_refinement_keeps_independent_literal_title_confirmation(self):
        self.legacy_separator_export('1pondo 010120_001 Alice scene')
        with contextlib.redirect_stdout(io.StringIO()):
            changes=refine_separator_output(self.output)
        self.assertEqual(changes['rejected_matches'],0)
        self.assertEqual(changes['retained_title_confirmations'],1)
        with connect(self.output) as db:
            row=db.execute('SELECT decision,evidence FROM matches WHERE target_id=1').fetchone()
            self.assertEqual(row[0],'confirmed')
            evidence=json.loads(row[1])
            self.assertEqual(evidence['target_identity']['code'],'date:010120-001')
            self.assertEqual(evidence['reference_identity']['code'],'date:010120_001')
            self.assertEqual(evidence['separator_review']['match_basis'],'literal_title_code')

    def test_review_cannot_confirm_legacy_separator_collision(self):
        self.legacy_separator_export('1pondo 010120-001')
        with contextlib.redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(ValueError,'conflicting complete codes'):
                review_output(self.output,[dict(target_id=1,reference_id=2,decision='confirmed',reason='Same digits')])

    def prepare_confirmed_candidates(self):
        with connect(self.source) as db:
            db.execute("UPDATE items SET name='010120_001' WHERE id=1")
            for row in [item(4,'caribbeancom','010120_001','caribbeancom'),
                        item(5,'another','010120_001','another')]:
                db.execute('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)',(*row.values(),b'original',None))
        self.run_scan()
        with connect(self.output) as db:
            db.execute("UPDATE matches SET decision='confirmed',proposed_isPrimary=0 WHERE target_id=1 AND reference_id=2")
            db.execute("UPDATE matches SET decision='rejected',proposed_isPrimary=NULL WHERE target_id=1 AND reference_id=4")
            db.execute("DELETE FROM run_metadata WHERE key='confirmed_candidate_policy'")

    def test_pruning_removes_only_nonconfirmed_candidates_and_preserves_primary_and_source(self):
        self.prepare_confirmed_candidates()
        source_before=fingerprint(self.source)
        with connect(self.output) as db:
            items_before=db.execute('SELECT * FROM items ORDER BY id').fetchall()
            primary=db.execute('SELECT * FROM matches WHERE target_id=1 AND reference_id=2').fetchone()
            unresolved=db.execute('SELECT * FROM matches WHERE target_id=3 ORDER BY reference_id').fetchall()
        with contextlib.redirect_stdout(io.StringIO()):
            changes=prune_confirmed_output(self.output)
            repeated=prune_confirmed_output(self.output)
        self.assertEqual(changes,dict(removed_matches=2,affected_targets=1,removed_decisions={'rejected':1,'uncertain':1}))
        self.assertEqual(repeated['removed_matches'],0)
        with connect(self.output) as db:
            self.assertEqual(db.execute('SELECT * FROM items ORDER BY id').fetchall(),items_before)
            self.assertEqual(db.execute('SELECT * FROM matches WHERE target_id=1').fetchall(),[primary])
            self.assertEqual(db.execute('SELECT * FROM matches WHERE target_id=3 ORDER BY reference_id').fetchall(),unresolved)
            self.assertEqual(db.execute('SELECT * FROM items_reference WHERE item_id=1').fetchall(),[(1,2)])
            self.assertEqual(db.execute('PRAGMA foreign_key_check').fetchall(),[])
            self.assertEqual(db.execute('PRAGMA integrity_check').fetchone()[0],'ok')
            metadata=dict(db.execute('SELECT key,value FROM run_metadata'))
            self.assertTrue(Path(metadata['confirmed_candidate_prune_backup_path']).exists())
            with self.assertRaises(sqlite3.IntegrityError):
                db.execute("INSERT INTO matches VALUES (1,4,'confirmed',0,'Second primary','{}','rule')")
        self.assertEqual(fingerprint(self.source),source_before)

    def test_scan_finishes_with_only_confirmed_primary_candidates(self):
        self.prepare_confirmed_candidates()
        reviews=[dict(target_id=1,reference_id=2,decision='confirmed',reason='Matching studio'),
                 dict(target_id=1,reference_id=4,decision='rejected',reason='Different studio')]
        with contextlib.redirect_stdout(io.StringIO()):
            replay=scan(self.source,self.output,reviews=reviews)
        with connect(replay) as db:
            self.assertEqual(db.execute('SELECT target_id,reference_id,decision FROM matches WHERE target_id=1').fetchall(),[(1,2,'confirmed')])
            self.assertEqual(db.execute('SELECT count(*) FROM matches WHERE target_id=3').fetchone()[0],3)

    def test_pruning_does_not_choose_between_multiple_confirmed_references(self):
        self.prepare_confirmed_candidates()
        with connect(self.output) as db:
            db.execute('DROP INDEX idx_matches_confirmed_target')
            db.execute("UPDATE matches SET decision='confirmed',proposed_isPrimary=0 WHERE target_id=1 AND reference_id=4")
        before=fingerprint(self.output)
        with contextlib.redirect_stdout(io.StringIO()),self.assertRaisesRegex(ValueError,'multiple confirmed'):
            prune_confirmed_output(self.output)
        self.assertEqual(fingerprint(self.output),before)

    def test_confirmed_link_sync_preserves_manual_matches_and_allows_shared_references(self):
        self.run_scan()
        source_before=fingerprint(self.source)
        with connect(self.output) as db:
            db.execute("UPDATE matches SET decision='confirmed',proposed_isPrimary=0,reason='Manual review' WHERE target_id=3")
            db.execute('DELETE FROM items_reference WHERE item_id=3')
            matches_before=db.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall()
            items_before=db.execute('SELECT * FROM items ORDER BY id').fetchall()
        with contextlib.redirect_stdout(io.StringIO()):
            changes=sync_confirmed_output(self.output)
        self.assertEqual(changes,dict(previous_links=1,confirmed_links=2))
        with connect(self.output) as db:
            self.assertEqual(db.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall(),matches_before)
            self.assertEqual(db.execute('SELECT * FROM items ORDER BY id').fetchall(),items_before)
            self.assertEqual(db.execute('SELECT * FROM items_reference ORDER BY item_id').fetchall(),[(1,2),(3,2)])
            self.assertEqual(db.execute('PRAGMA foreign_key_check').fetchall(),[])
            metadata=dict(db.execute('SELECT key,value FROM run_metadata'))
            self.assertEqual(metadata['items_reference_policy'],'confirmed-only')
            self.assertTrue(Path(metadata['confirmed_links_sync_backup_path']).exists())
            db.execute("UPDATE matches SET decision='rejected',proposed_isPrimary=NULL WHERE target_id=3")
        with contextlib.redirect_stdout(io.StringIO()):
            sync_confirmed_output(self.output)
        with connect(self.output) as db:
            self.assertEqual(db.execute('SELECT * FROM items_reference').fetchall(),[(1,2)])
            self.assertEqual(db.execute('SELECT decision FROM matches WHERE target_id=3').fetchone()[0],'rejected')
        with contextlib.redirect_stdout(io.StringIO()):
            review_output(self.output,[dict(target_id=3,reference_id=2,decision='confirmed',reason='Manual confirmation')])
        with connect(self.output) as db:
            self.assertEqual(db.execute('SELECT * FROM items_reference ORDER BY item_id').fetchall(),[(1,2),(3,2)])
        self.assertEqual(fingerprint(self.source),source_before)

    def test_confirmed_link_sync_rolls_back_when_a_confirmed_item_is_missing(self):
        self.run_scan()
        with connect(self.output) as db:
            db.execute('UPDATE matches SET reference_id=999 WHERE target_id=1')
        before=fingerprint(self.output)
        with contextlib.redirect_stdout(io.StringIO()),self.assertRaises(sqlite3.IntegrityError):
            sync_confirmed_output(self.output)
        self.assertEqual(fingerprint(self.output),before)

    def test_full_original_rows_proposals_and_source_unchanged(self):
        before = fingerprint(self.source)
        self.run_scan()
        self.assertEqual(before, fingerprint(self.source))
        with connect(self.output) as result, connect(self.source) as source:
            self.assertEqual(result.execute('SELECT * FROM items ORDER BY id').fetchall(),
                             source.execute('SELECT * FROM items ORDER BY id').fetchall())
            self.assertEqual(result.execute('SELECT isPrimary FROM items').fetchone()[0], 1)
            self.assertEqual(result.execute('SELECT proposed_isPrimary FROM matches WHERE target_id=1').fetchone()[0], 0)
            self.assertEqual(result.execute('SELECT id FROM review_items').fetchone()[0], 3)
            self.assertEqual(result.execute('SELECT base FROM reference_items').fetchone()[0], '1pondo')
            self.assertEqual(result.execute('SELECT * FROM items_reference ORDER BY item_id,reference_id').fetchall(),
                             [(1, 2), (3, 2)])
            self.assertEqual(result.execute('PRAGMA foreign_key_check').fetchall(), [])
            self.assertEqual(result.execute('PRAGMA integrity_check').fetchone()[0], 'ok')

    def test_existing_output_is_preserved(self):
        first = self.run_scan()
        before = fingerprint(first)
        second = self.run_scan()
        self.assertNotEqual(first, second)
        self.assertEqual(before, fingerprint(first))

    def test_reviews_update_views_and_keep_original_rows_and_rejected_links(self):
        self.run_scan()
        before = fingerprint(self.source)
        reviews = [{'target_id': 3, 'reference_id': 2, 'decision': 'rejected',
                    'reason': '作品所属来源不同，编号相同不足以确认。'}]
        with contextlib.redirect_stdout(io.StringIO()):
            review_output(self.output, reviews)
        with connect(self.output) as result:
            self.assertEqual(result.execute('SELECT count(*) FROM items').fetchone()[0], 3)
            self.assertEqual(result.execute('SELECT count(*) FROM review_items').fetchone()[0], 0)
            self.assertEqual(result.execute('SELECT id,extra_blob FROM rejected_items').fetchone(), (3, b'\x00\xff'))
            self.assertEqual(result.execute('SELECT stage,proposed_isPrimary FROM matches WHERE target_id=3').fetchone(),
                             ('semantic_review', None))
            self.assertEqual(result.execute('SELECT reference_id FROM items_reference WHERE item_id=3').fetchone()[0], 2)
        self.assertEqual(before, fingerprint(self.source))

    def test_confirmed_review_keeps_original_and_is_reproducible(self):
        self.run_scan()
        before = fingerprint(self.source)
        decisions = [{'target_id': 3, 'reference_id': 2, 'decision': 'confirmed',
                      'reason': 'Explicitly reviewed classification error'}]
        with contextlib.redirect_stdout(io.StringIO()):
            review_output(self.output, decisions)
            replay = scan(self.source, self.output, decisions)
        with connect(self.output) as first, connect(replay) as second:
            self.assertEqual(first.execute('SELECT * FROM items ORDER BY id').fetchall(),
                             second.execute('SELECT * FROM items ORDER BY id').fetchall())
            self.assertEqual(first.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall(),
                             second.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall())
            self.assertEqual(first.execute('SELECT * FROM items_reference ORDER BY item_id,reference_id').fetchall(),
                             second.execute('SELECT * FROM items_reference ORDER BY item_id,reference_id').fetchall())
            self.assertEqual(first.execute('SELECT isPrimary FROM items WHERE id=3').fetchone()[0], 1)
            self.assertEqual(first.execute('SELECT proposed_isPrimary FROM matches WHERE target_id=3').fetchone()[0], 0)
            self.assertEqual(first.execute("SELECT target_id FROM matches WHERE reference_id=2 AND decision='confirmed' ORDER BY target_id").fetchall(),[(1,),(3,)])
            self.assertEqual(first.execute('SELECT item_id,reference_id FROM items_reference WHERE reference_id=2 ORDER BY item_id').fetchall(),[(1,2),(3,2)])
        self.assertEqual(before, fingerprint(self.source))

    def test_multiple_references_all_statuses_and_relational_constraints(self):
        with connect(self.source) as db:
            db.execute("UPDATE items SET name='010120_001' WHERE id=1")
            row = item(4, 'caribbeancom', '010120_001', 'caribbeancom')
            db.execute('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)', (*row.values(), b'other', None))
        self.run_scan()
        decisions = [
            {'target_id': 1, 'reference_id': 2, 'decision': 'confirmed', 'reason': 'Correct studio'},
            {'target_id': 1, 'reference_id': 4, 'decision': 'rejected', 'reason': 'Different studio'},
            {'target_id': 3, 'reference_id': 2, 'decision': 'uncertain', 'reason': 'Still uncertain'},
            {'target_id': 3, 'reference_id': 4, 'decision': 'rejected', 'reason': 'Not this reference'},
        ]
        with contextlib.redirect_stdout(io.StringIO()):
            review_output(self.output, decisions)
        with connect(self.output) as result, connect(self.source) as source:
            self.assertEqual(result.execute('SELECT * FROM items ORDER BY id').fetchall(),
                             source.execute('SELECT * FROM items ORDER BY id').fetchall())
            self.assertEqual(result.execute('SELECT * FROM items_reference ORDER BY item_id,reference_id').fetchall(),
                             [(1, 2), (3, 2), (3, 4)])
            self.assertEqual(result.execute('SELECT id FROM review_items').fetchall(), [(3,)])
            self.assertEqual(result.execute('SELECT id FROM rejected_items').fetchall(), [])
            result.execute('PRAGMA foreign_keys=ON')
            with self.assertRaises(sqlite3.IntegrityError):
                result.execute('INSERT INTO items_reference VALUES (1,999)')
            with self.assertRaises(sqlite3.IntegrityError):
                result.execute('INSERT INTO items_reference VALUES (999,2)')
            with self.assertRaises(sqlite3.IntegrityError):
                result.execute('INSERT INTO items_reference VALUES (1,2)')

    def add_correction_reference(self):
        with connect(self.source) as db:
            row = item(5, 'javfree', 'heyzo-9999', 'heyzo', title='User-selected reference')
            db.execute('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)', (*row.values(), b'\x01\x00\xff', None))
        return [{'target_id': 1, 'previous_reference_id': 2, 'reference_id': 5,
                 'decision': 'confirmed', 'reason': 'Authoritative user correction'}]

    def test_user_correction_replaces_reference_imports_original_and_is_reproducible(self):
        corrections = self.add_correction_reference()
        self.run_scan()
        source_before = fingerprint(self.source)
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(correct_output(self.output, corrections), 1)
            self.assertEqual(correct_output(self.output, corrections), 0)
            replay = scan(self.source, self.output, corrections=corrections)
        with connect(self.output) as result, connect(replay) as reproduced, connect(self.source) as source:
            self.assertEqual(result.execute('SELECT * FROM items ORDER BY id').fetchall(),
                             source.execute('SELECT * FROM items ORDER BY id').fetchall())
            self.assertEqual(result.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall(),
                             reproduced.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall())
            self.assertEqual(result.execute('SELECT * FROM items_reference ORDER BY item_id,reference_id').fetchall(),
                             [(1, 5), (3, 2)])
            self.assertEqual(result.execute('SELECT decision,proposed_isPrimary,stage FROM matches WHERE target_id=1').fetchone(),
                             ('confirmed', 0, 'user_correction'))
            self.assertIsNone(result.execute('SELECT 1 FROM matches WHERE target_id=1 AND reference_id=2').fetchone())
            self.assertEqual(result.execute('SELECT id FROM items WHERE id=2').fetchone()[0], 2)
            evidence = json.loads(result.execute('SELECT evidence FROM matches WHERE target_id=1').fetchone()[0])
            self.assertEqual(evidence['user_correction']['previous_match']['reference_id'], 2)
            self.assertEqual(result.execute('PRAGMA foreign_key_check').fetchall(), [])
        self.assertEqual(source_before, fingerprint(self.source))

    def test_invalid_user_correction_rolls_back_reference_import_and_key_change(self):
        corrections = self.add_correction_reference()
        self.run_scan()
        before = fingerprint(self.output)
        corrections.append({'target_id': 999, 'previous_reference_id': 2, 'reference_id': 5,
                            'decision': 'confirmed', 'reason': 'Missing previous match'})
        with self.assertRaises(ValueError), contextlib.redirect_stdout(io.StringIO()):
            correct_output(self.output, corrections)
        self.assertEqual(before, fingerprint(self.output))
        with connect(self.output) as db:
            self.assertIsNone(db.execute('SELECT 1 FROM items WHERE id=5').fetchone())
            self.assertEqual(db.execute('SELECT reference_id FROM matches WHERE target_id=1').fetchone()[0], 2)

    def prepare_title_baseline(self, multiple=False):
        with connect(self.source) as db:
            title = '一本道 020120_007 Alice scene' + (' and 020220_008 Bob scene' if multiple else '')
            rows = [item(4,'javfree','1pondo-020120_999','1pondo',title=title,tag=';Alice;',date='2024-01-01'),
                    item(5,'1pondo','020120_007','1pondo',title='Alice scene',tag=';Alice;',date='2020-02-01')]
            if multiple:
                rows.append(item(6,'1pondo','020220_008','1pondo',title='Bob scene',date='2020-02-02'))
            for row in rows:
                db.execute('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)',(*row.values(),b'original-title-row',None))
        self.run_scan()
        # Simulate an older export that had not yet recovered these title pairs.
        with connect(self.output) as db:
            db.execute('DELETE FROM items_reference WHERE item_id=4')
            db.execute('DELETE FROM matches WHERE target_id=4')
            db.execute('DELETE FROM items WHERE id IN (4,5,6)')
        return [{'target_id':4,'reference_id':5,'decision':'confirmed','reason':'Reviewed full title code, studio and scene'}]

    def test_title_refinement_imports_originals_preserves_confirmed_and_replays(self):
        reviews = self.prepare_title_baseline()
        source_before = fingerprint(self.source)
        with connect(self.output) as db:
            protected = db.execute('SELECT * FROM matches WHERE target_id=1').fetchone()
        with contextlib.redirect_stdout(io.StringIO()):
            changes = refine_title_output(self.output,reviews)
            repeated = refine_title_output(self.output,reviews)
            replay = scan(self.source,self.output,title_reviews=reviews)
        self.assertEqual(changes['added_matches'],1)
        self.assertEqual(changes['imported_items'],2)
        self.assertEqual(repeated['added_matches'],0)
        self.assertEqual(repeated['reconsidered_matches'],0)
        with connect(self.output) as db, connect(self.source) as source, connect(replay) as reproduced:
            self.assertEqual(db.execute('SELECT * FROM items ORDER BY id').fetchall(),source.execute('SELECT * FROM items ORDER BY id').fetchall())
            self.assertEqual(db.execute('SELECT * FROM matches WHERE target_id=1').fetchone(),protected)
            self.assertEqual(db.execute('SELECT reference_id,decision,stage FROM matches WHERE target_id=4').fetchone(),(5,'confirmed','title_code_review'))
            self.assertEqual(db.execute('SELECT target_id,reference_id,decision FROM matches ORDER BY target_id,reference_id').fetchall(),
                             reproduced.execute('SELECT target_id,reference_id,decision FROM matches ORDER BY target_id,reference_id').fetchall())
            self.assertEqual(db.execute('PRAGMA foreign_key_check').fetchall(),[])
        self.assertEqual(source_before,fingerprint(self.source))

    def test_ambiguous_title_confirmation_rolls_back_imports_and_matches(self):
        reviews = self.prepare_title_baseline(multiple=True)
        before = fingerprint(self.output)
        with self.assertRaises(ValueError),contextlib.redirect_stdout(io.StringIO()):
            refine_title_output(self.output,reviews)
        self.assertEqual(before,fingerprint(self.output))
        with connect(self.output) as db:
            self.assertEqual(db.execute('SELECT count(*) FROM items WHERE id IN (4,5,6)').fetchone()[0],0)
            self.assertIsNone(db.execute('SELECT 1 FROM matches WHERE target_id=4').fetchone())

    def test_user_correction_takes_priority_over_title_fallback(self):
        corrections = self.add_correction_reference()
        with connect(self.source) as db:
            db.execute("UPDATE items SET title='一本道 010120_099 Another scene' WHERE id=1")
            row = item(6,'1pondo','010120_099','1pondo',title='Another scene')
            db.execute('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)',(*row.values(),b'original',None))
        with contextlib.redirect_stdout(io.StringIO()):
            scan(self.source,self.output,corrections=corrections)
            refine_title_output(self.output)
        with connect(self.output) as db:
            self.assertEqual(db.execute('SELECT reference_id,decision,stage FROM matches WHERE target_id=1').fetchall(),[(5,'confirmed','user_correction')])

    def test_rejected_refresh_preserves_old_rejections_and_limits_aggregator_scope(self):
        with connect(self.source) as db:
            db.execute("UPDATE items SET title='一本道 020120_007 Alice scene',tag=';Alice;' WHERE id=3")
            rows = [item(4,'javfree','1pondo-020120_007','1pondo',title='一本道 020120_007 Alice scene',tag=';Alice;'),
                    item(5,'avsox','020120_007','1pondo',title='020120_007 Alice scene',tag=';Alice;'),
                    item(6,'caribbeancom','020120_007','caribbeancom',title='Different studio')]
            for row in rows:
                db.execute('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)',(*row.values(),b'original',None))
        rejected_reviews = [{'target_id':tid,'reference_id':6,'decision':'rejected','reason':'Wrong studio'} for tid in (4,5)]
        with contextlib.redirect_stdout(io.StringIO()):
            scan(self.source,self.output,reviews=rejected_reviews)
            before = refine_title_output(self.output)
        self.assertEqual(before['added_matches'],0)
        title_reviews = [{'target_id':4,'reference_id':5,'decision':'confirmed','reason':'Same title and actor; choose avsox primary'},
                         {'target_id':5,'reference_id':4,'decision':'rejected','reason':'Reverse alias direction, preserve avsox as primary'}]
        source_before = fingerprint(self.source)
        with contextlib.redirect_stdout(io.StringIO()):
            refine_title_output(self.output,title_reviews,rejected_reference_scope='include-aggregators')
            replay = scan(self.source,self.output,reviews=rejected_reviews,title_reviews=title_reviews,
                          rejected_reference_scope='include-aggregators')
        with connect(self.output) as db,connect(replay) as reproduced:
            self.assertIsNone(db.execute('SELECT decision FROM matches WHERE target_id=4 AND reference_id=6').fetchone())
            self.assertEqual(db.execute('SELECT decision FROM matches WHERE target_id=4 AND reference_id=5').fetchone()[0],'confirmed')
            self.assertEqual(db.execute('SELECT decision FROM matches WHERE target_id=5 AND reference_id=4').fetchone()[0],'rejected')
            self.assertIsNone(db.execute('SELECT 1 FROM matches WHERE target_id=3 AND reference_id IN (4,5)').fetchone())
            self.assertEqual(db.execute('SELECT target_id,reference_id,decision FROM matches ORDER BY target_id,reference_id').fetchall(),
                             reproduced.execute('SELECT target_id,reference_id,decision FROM matches ORDER BY target_id,reference_id').fetchall())
        with self.assertRaises(ValueError),contextlib.redirect_stdout(io.StringIO()):
            refine_title_output(self.output,[dict(title_reviews[1],decision='confirmed')])
        self.assertEqual(source_before,fingerprint(self.source))

    def prepare_full_title_audit(self, status='rejected_after_review'):
        with connect(self.source) as db:
            row=item(4,'1pondo','010120_002','1pondo',title='Other reference')
            db.execute('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)',(*row.values(),b'\x00\xffaudit',None))
        self.run_scan()
        csv_path=Path(self.temp.name)/'audit.csv'
        fields=('target_id','reference_id','current_decision','audit_status','match_basis','title_number',
                'reference_name','target_title','reference_title')
        new_target = 1 if status=='covered_by_confirmed_chain' else 3
        records=[(1,2,'confirmed','existing_confirmed','title_code','date:010120_001','010120_001','',''),
                 (3,2,'uncertain','existing_uncertain','title_code','date:010120_001','010120_001','',''),
                 (new_target,4,'not_recorded',status,'title_code','date:010120_002','010120_002','','Other reference')]
        with csv_path.open('w',encoding='utf-8-sig',newline='') as stream:
            writer=csv.writer(stream);writer.writerow(fields);writer.writerows(records)
        return dict(source=str(self.source),csv=str(csv_path),audit_date='2026-12-11',title_candidate_pairs=3,
                    reviewed_direct_candidates=[dict(target_id=new_target,reference_id=4,status=status,reason='Reviewed audit result')],
                    other_confirmed_records=[])

    def test_full_title_audit_updates_evidence_adds_candidates_and_replays(self):
        audit=self.prepare_full_title_audit()
        before=fingerprint(self.source)
        with connect(self.output) as db:
            primary=db.execute('SELECT reference_id,decision,proposed_isPrimary,reason,stage FROM matches WHERE target_id=1').fetchone()
        with contextlib.redirect_stdout(io.StringIO()):
            first=apply_title_audit_output(self.output,audit)
            second=apply_title_audit_output(self.output,audit)
            replay=scan(self.source,self.output,audit_report=audit)
        self.assertEqual(first['added_matches'],1)
        self.assertEqual(first['updated_evidence'],2)
        self.assertEqual(second['added_matches'],0)
        self.assertEqual(second['updated_evidence'],0)
        with connect(self.output) as db,connect(self.source) as source,connect(replay) as reproduced:
            self.assertEqual(db.execute('SELECT reference_id,decision,proposed_isPrimary,reason,stage FROM matches WHERE target_id=1 AND reference_id=2').fetchone(),primary)
            self.assertEqual(db.execute('SELECT decision,stage FROM matches WHERE target_id=3 AND reference_id=4').fetchone(),('rejected','title_audit'))
            self.assertEqual(db.execute('SELECT * FROM items WHERE id=4').fetchone(),source.execute('SELECT * FROM items WHERE id=4').fetchone())
            self.assertEqual(db.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall(),
                             reproduced.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall())
            self.assertEqual(db.execute('SELECT * FROM items_reference ORDER BY item_id,reference_id').fetchall(),[(1,2),(3,2),(3,4)])
            self.assertEqual(db.execute('PRAGMA foreign_key_check').fetchall(),[])
        self.assertEqual(before,fingerprint(self.source))

    def test_stale_title_audit_does_not_change_the_export(self):
        audit=self.prepare_full_title_audit()
        path=Path(audit['csv'])
        path.write_text(path.read_text(encoding='utf-8-sig').replace('1,2,confirmed','1,2,uncertain'),encoding='utf-8')
        before=fingerprint(self.output)
        with self.assertRaises(ValueError),contextlib.redirect_stdout(io.StringIO()):
            apply_title_audit_output(self.output,audit)
        self.assertEqual(before,fingerprint(self.output))

    def test_title_audit_validates_and_preserves_an_indirect_confirmed_chain(self):
        audit=self.prepare_full_title_audit(status='covered_by_confirmed_chain')
        before=fingerprint(self.output)
        with self.assertRaises(ValueError),contextlib.redirect_stdout(io.StringIO()):
            apply_title_audit_output(self.output,audit)
        self.assertEqual(before,fingerprint(self.output))
        with connect(self.source) as source:
            original=source.execute('SELECT * FROM items WHERE id=4').fetchone()
        with connect(self.output) as db:
            db.execute('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)',original)
            db.execute("INSERT INTO matches VALUES (2,4,'confirmed',0,'Known confirmed alias','{}','rule')")
            db.execute('INSERT INTO items_reference VALUES (2,4)')
        with contextlib.redirect_stdout(io.StringIO()):
            apply_title_audit_output(self.output,audit)
        with connect(self.output) as db:
            self.assertEqual(db.execute("SELECT reference_id FROM matches WHERE target_id=1 AND decision='confirmed'").fetchall(),[(2,)])
            self.assertIsNone(db.execute('SELECT decision FROM matches WHERE target_id=1 AND reference_id=4').fetchone())
            self.assertEqual(db.execute("SELECT target_id,reference_id FROM matches WHERE decision='confirmed' ORDER BY target_id").fetchall(),[(1,2),(2,4)])

    def make_legacy_export(self):
        self.run_scan()
        with connect(self.source) as source:
            schema = source.execute("SELECT sql FROM sqlite_master WHERE name='items'").fetchone()[0]
        with connect(self.output) as db:
            legacy_rows = {table: db.execute('SELECT * FROM '+table).fetchall()
                           for table in ('review_items', 'rejected_items', 'reference_items')}
            confirmed = db.execute('''SELECT * FROM items WHERE id IN
                (SELECT target_id FROM matches WHERE decision='confirmed')''').fetchall()
            db.execute('DROP TABLE items_reference')
            for table, rows in legacy_rows.items():
                db.execute('DROP VIEW '+table)
                db.execute(schema.replace('CREATE TABLE "items"', 'CREATE TABLE '+table, 1))
                db.executemany('INSERT INTO '+table+' VALUES (?,?,?,?,?,?,?,?,?,?,?)', rows)
            db.execute('DELETE FROM items')
            db.executemany('INSERT INTO items VALUES (?,?,?,?,?,?,?,?,?,?,?)', confirmed)
            db.execute("DELETE FROM run_metadata WHERE key='output_schema_version'")

    def test_upgrade_backs_up_merges_deduplicates_and_is_idempotent(self):
        self.make_legacy_export()
        # An identical original row in two legacy tables must be copied once.
        with connect(self.output) as db:
            db.execute('INSERT INTO review_items SELECT * FROM reference_items')
            before_matches = db.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall()
        source_before = fingerprint(self.source)
        with contextlib.redirect_stdout(io.StringIO()):
            backup = upgrade_output(self.output)
        self.assertTrue(backup.is_file())
        with connect(backup) as original:
            self.assertEqual(original.execute('SELECT count(*) FROM items').fetchone()[0], 1)
            self.assertEqual(original.execute("SELECT type FROM sqlite_master WHERE name='review_items'").fetchone()[0], 'table')
        with connect(self.output) as upgraded, connect(self.source) as source:
            self.assertEqual(upgraded.execute('SELECT * FROM items ORDER BY id').fetchall(),
                             source.execute('SELECT * FROM items ORDER BY id').fetchall())
            self.assertEqual(upgraded.execute('SELECT * FROM matches ORDER BY target_id,reference_id').fetchall(), before_matches)
            self.assertEqual(upgraded.execute('SELECT * FROM items_reference ORDER BY item_id,reference_id').fetchall(), [(1, 2), (3, 2)])
            for table in ('review_items', 'rejected_items', 'reference_items'):
                self.assertEqual(upgraded.execute('SELECT type FROM sqlite_master WHERE name=?', (table,)).fetchone()[0], 'view')
            self.assertEqual(upgraded.execute('PRAGMA foreign_key_check').fetchall(), [])
        upgraded_before = fingerprint(self.output)
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertIsNone(upgrade_output(self.output))
        self.assertEqual(upgraded_before, fingerprint(self.output))
        self.assertEqual(source_before, fingerprint(self.source))

    def test_upgrade_conflicting_duplicates_rolls_back(self):
        self.make_legacy_export()
        with connect(self.output) as db:
            db.execute('INSERT INTO review_items SELECT * FROM items')
            db.execute("UPDATE review_items SET title='conflicting original' WHERE id=1")
        before = fingerprint(self.output)
        with self.assertRaises(ValueError), contextlib.redirect_stdout(io.StringIO()):
            upgrade_output(self.output)
        self.assertEqual(before, fingerprint(self.output))
        with connect(self.output) as db:
            self.assertEqual(db.execute("SELECT type FROM sqlite_master WHERE name='review_items'").fetchone()[0], 'table')
            self.assertIsNone(db.execute("SELECT name FROM sqlite_master WHERE name='items_reference'").fetchone())

    def test_upgrade_missing_endpoint_rolls_back_ddl_and_source_is_rejected(self):
        self.make_legacy_export()
        with connect(self.output) as db:
            db.execute('UPDATE matches SET reference_id=999 WHERE target_id=1')
        before = fingerprint(self.output)
        with self.assertRaises(sqlite3.IntegrityError), contextlib.redirect_stdout(io.StringIO()):
            upgrade_output(self.output)
        self.assertEqual(before, fingerprint(self.output))
        with connect(self.output) as db:
            self.assertEqual(db.execute("SELECT type FROM sqlite_master WHERE name='reference_items'").fetchone()[0], 'table')
            self.assertIsNone(db.execute("SELECT name FROM sqlite_master WHERE name='items_reference'").fetchone())
        source_before = fingerprint(self.source)
        with self.assertRaises(ValueError):
            upgrade_output(self.source)
        self.assertEqual(source_before, fingerprint(self.source))

    def test_invalid_review_rolls_back_and_source_cannot_be_review_output(self):
        self.run_scan()
        with self.assertRaises(ValueError), contextlib.redirect_stdout(io.StringIO()):
            review_output(self.output, [
                {'target_id': 3, 'reference_id': 2, 'decision': 'confirmed', 'reason': 'test'},
                {'target_id': 999, 'reference_id': 2, 'decision': 'confirmed', 'reason': 'invalid'},
            ])
        with connect(self.output) as result:
            self.assertEqual(result.execute('SELECT decision FROM matches WHERE target_id=3').fetchone()[0], 'uncertain')
        before = fingerprint(self.source)
        with self.assertRaises(ValueError):
            review_output(self.source, [])
        self.assertEqual(before, fingerprint(self.source))


if __name__ == '__main__':
    unittest.main()
