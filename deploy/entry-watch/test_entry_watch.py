"""python3 deploy/entry-watch/test_entry_watch.py"""
import importlib.util, json, pathlib, sys, tempfile, unittest
from unittest import mock

spec = importlib.util.spec_from_file_location("ew", pathlib.Path(__file__).with_name("entry-watch.py"))
ew = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ew)


class Watch(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.now, self.sent, self.mail_ok = 1_800_000_000, [], True

    def run_once(self, api=True, cn=True, collector=True, origin=True):
        def healthy(host, ip=None):
            ok = origin if ip else {"api.latekin.cloud": api, "cn.latekin.cloud": cn}[host]
            return ok, "HTTP 200" if ok else "timed out"

        def coll():
            if collector is None:
                raise RuntimeError("no db")
            return collector, "x"

        def send(subject, body):
            if not self.mail_ok:
                raise OSError("smtp")
            self.sent.append((subject, body))

        self.now += 60
        with mock.patch.multiple(ew, healthy=healthy, collector=coll, send=send), mock.patch.object(ew.time, "time", lambda: self.now), \
                mock.patch.object(ew.socket, "gethostbyname", lambda h: "192.0.2.1"), \
                mock.patch.object(sys, "argv", ["x", "--state", self.dir.name + "/s.json"]):
            try:
                ew.main()
            except SystemExit:
                pass

    def times(self, n, **kw):
        for _ in range(n):
            self.run_once(**kw)

    def test_blips_are_quiet(self):
        for _ in range(5):
            self.times(2, api=False)
            self.times(1)
        self.assertEqual(self.sent, [])

    def test_down_once_then_recovered_once(self):
        self.times(3, api=False, cn=False)
        self.assertEqual(len(self.sent), 1)
        self.assertIn("192.0.2.1", self.sent[0][1])
        self.times(30, api=False, cn=False)
        self.assertEqual(len(self.sent), 1)
        self.times(2)
        self.times(1, api=False, cn=False)  # 还没好稳，不说恢复
        self.assertEqual(len(self.sent), 1)
        self.times(10)
        self.assertEqual(len(self.sent), 2)
        self.assertIn("已恢复", self.sent[1][0])

    def test_reminds_when_it_stays_down(self):
        self.times(3 + 360, api=False)
        self.assertEqual(len(self.sent), 2)

    def test_says_when_switching_is_useless(self):
        self.times(3, api=False, cn=False, origin=False)
        self.assertIn("切换入口没有用", self.sent[0][1])
        self.assertNotIn("192.0.2.1", self.sent[0][1])

    def test_only_cn(self):
        self.times(3, cn=False)
        self.assertIn("先改用 api", self.sent[0][1])
        self.assertNotIn("192.0.2.1", self.sent[0][1])

    def test_collector(self):
        self.times(5, collector=None)  # 查不到不算失联
        self.assertEqual(self.sent, [])
        self.times(3, collector=False)
        self.assertIn("用户请求不受影响", self.sent[0][1])

    def test_mail_is_retried(self):
        self.mail_ok = False
        self.times(5, api=False)
        self.mail_ok = True
        self.times(1, api=False)
        self.assertEqual(len(self.sent), 1)

    def test_subscriptions(self):
        self.assertTrue(ew.wants("[]"))
        self.assertTrue(ew.wants(json.dumps([{"events": ["line_degraded"]}])))
        self.assertFalse(ew.wants(json.dumps([{"events": ["balance_low"]}])))


unittest.main()
