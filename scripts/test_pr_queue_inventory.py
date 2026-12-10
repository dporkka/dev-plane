import datetime
import json
import pathlib
import tempfile
import unittest
from unittest.mock import patch

from pr_queue_inventory import parse_pages, capture
from pr_queue_schedule import main as schedule_main

REPO = 'acme/example'
SHA = 'a' * 40

def node(number=1, head_ref='topic', base_ref='main', draft=True):
    return dict(number=number,title='test',url='https://github.com/acme/example/pull/1',
                isDraft=draft,headRefName=head_ref,headRefOid=SHA,
                baseRefName=base_ref,baseRefOid='b'*40,
                headRepository=dict(nameWithOwner=REPO),
                baseRepository=dict(nameWithOwner=REPO))

def page(nodes, total=None, more=False, cursor=None):
    return dict(data=dict(repository=dict(nameWithOwner=REPO,pullRequests=dict(
        totalCount=len(nodes) if total is None else total, nodes=nodes,
        pageInfo=dict(hasNextPage=more,endCursor=cursor)))))

class InventoryContractTests(unittest.TestCase):
    def test_complete_capture_is_consumed_by_actual_scheduler(self):
        pages=[page([node()],2,True,'first'),page([node(2,'child','topic',False)],2,False,'last')]
        with tempfile.TemporaryDirectory() as temp:
            root=pathlib.Path(temp)
            out=root/'inventory'
            plan=root/'plan'; plan.mkdir()
            with patch('pr_queue_inventory.fetch_pages',return_value=pages):
                capture([REPO],out)
            data=json.loads((out/'acme__example.json').read_text())
            self.assertEqual(data['nodes'][1]['parents'],[1])
            self.assertEqual(data['nodes'][1]['base_sha'],'b'*40)
            self.assertIs(data['nodes'][1]['draft'],False)
            schedule_main(out,plan)
            result=json.loads((plan/'integration-plan.json').read_text())
            self.assertIsNotNone(datetime.datetime.fromisoformat(result['generatedAt']).tzinfo)
            self.assertEqual(result['repositories'][0]['ordered'][1]['baseRepo'],REPO)

    def test_rejects_partial_duplicate_and_missing_identity(self):
        invalid=node(); invalid['headRepository']=None
        for pages in ([page([node()],2,False)], [page([node(),node()])],
                      [page([invalid])], [page([node()],1,True,'first')]):
            with self.subTest(pages=pages):
                with self.assertRaises(ValueError): parse_pages(REPO,pages)

    def test_capture_failure_never_emits_completed_summary(self):
        with tempfile.TemporaryDirectory() as temp:
            out=pathlib.Path(temp)/'inventory'
            with patch('pr_queue_inventory.fetch_pages',return_value=[page([node()],2,False)]):
                with self.assertRaises(ValueError): capture([REPO],out)
            self.assertFalse((out/'summary.json').exists())

    def test_rejects_existing_output_directory(self):
        with tempfile.TemporaryDirectory() as temp:
            with self.assertRaises(FileExistsError): capture([REPO],pathlib.Path(temp))

    def test_ancestry_proofs_not_invented_from_branch_names(self):
        with tempfile.TemporaryDirectory() as temp:
            out=pathlib.Path(temp)/'inventory'
            with patch('pr_queue_inventory.fetch_pages',return_value=[page([node(),node(2,'child','topic')])]):
                capture([REPO],out)
            self.assertEqual(json.loads((out/'priority-ancestry.json').read_text()),[])

if __name__=='__main__': unittest.main()
