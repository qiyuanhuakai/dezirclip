"""Synthetic release receipt validation only; no product, installer or clipboard runs."""
import copy
import json
import os
import re
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parents[1]))
import ci_linux_userns as userns
import release_identities as identity
import release_identity_guard as guard
from release_identity_packages import squashfs_offset
from release_identity_packages import windows_environment
from release_identity_packages import require_rehearsal_runtime
from release_identity_packages import unpack
from release_version import release_version

REVISION='a'*40
DIGEST='b'*64
VERSION = release_version(identity.ROOT)

def info(role,target):
    names=['dzc-core','dzc-platform','dzc-protocol','dzc-host']+(['dzc-service'] if role=='service' else [])
    return {'metadata_version':1,'component':role,'component_version':VERSION,'build_id':VERSION+'@'+REVISION,'source_revision':REVISION,'source_state':'verified_checkout','revision_origin':'explicit_checkout','target':identity.TARGETS[target],'protocol_version':{'major':1,'minor':0},'database_schema_version':25,'linked_components':[{'component':name,'version':VERSION} for name in names]}

def evaluate(machine,audit,number):
    accumulator=0;pc=0;program=guard.instructions(machine)
    for _ in range(100):
        code,jt,jf,value=program[pc]
        if code==0x20:accumulator=audit if value==4 else number
        elif code==0x54:accumulator&=value
        elif code==0x15:pc+=(jt if accumulator==value else jf)
        elif code==0x06:return value
        else:raise AssertionError('Unknown BPF instruction')
        pc+=1
    raise AssertionError('Filter did not return')

def userns_environment(temporary):
    return {
        "GITHUB_ACTIONS": "true", "RUNNER_ENVIRONMENT": "github-hosted",
        "RUNNER_TEMP": temporary, "GITHUB_RUN_ID": "123", "GITHUB_RUN_ATTEMPT": "2",
        "GITHUB_JOB": "tauri", "GITHUB_SHA": REVISION,
        "RUNNER_NAME": "synthetic-runner", "RUNNER_ARCH": "X64",
    }


class ReleaseIdentities(unittest.TestCase):
    def test_native_rehearsal_requires_current_branch_job_and_a_distinct_original_run(self):
        branch = 'codex/rehearsal'
        environment = {'GITHUB_ACTIONS': 'true', 'RUNNER_ENVIRONMENT': 'github-hosted',
                       'GITHUB_REPOSITORY': 'qiyuanhuakai/dezirclip', 'GITHUB_EVENT_NAME': 'workflow_dispatch',
                       'GITHUB_REF_TYPE': 'branch', 'GITHUB_WORKFLOW_REF':
                       'qiyuanhuakai/dezirclip/.github/workflows/release.yml@refs/heads/' + branch,
                       'GITHUB_RUN_ID': '2002', 'GITHUB_RUN_ATTEMPT': '1', 'GITHUB_SHA': REVISION}
        receipt = {'run_id': 2002, 'run_attempt': 1, 'producer_artifact_id': '234',
                   'rehearsal': {'run_id': 2001, 'run_attempt': 1, 'receipt_artifact_id': 235,
                                 'receipt_sha256': DIGEST, 'workflow_source_revision': REVISION}}
        require_rehearsal_runtime(receipt, environment)
        with self.assertRaisesRegex(ValueError, 'disposable Release branch job'):
            require_rehearsal_runtime(receipt, {**environment, 'GITHUB_REF_TYPE': 'tag'})
        with self.assertRaisesRegex(ValueError, 'provenance differs'):
            require_rehearsal_runtime(receipt, {**environment, 'GITHUB_SHA': 'f' * 40})
        with self.assertRaisesRegex(ValueError, 'provenance differs'):
            require_rehearsal_runtime({**receipt, 'rehearsal': {**receipt['rehearsal'], 'run_id': 2002}}, environment)

    def test_final_member_digest_requires_the_expected_source_across_read_blocks(self):
        with tempfile.TemporaryDirectory() as temporary:
            binary = Path(temporary) / "dzc.exe"
            binary.write_bytes(b"x" * ((1 << 20) - 10) + REVISION.encode("ascii") + b"payload")
            self.assertEqual(identity.sha(binary, revision=REVISION), identity.sha(binary))
            with self.assertRaisesRegex(ValueError, "lacks the expected source revision"):
                identity.sha(binary, revision="b" * 40)

    def test_final_mount_step_requires_the_original_run_receipt_and_only_reads_sysctl(self):
        with tempfile.TemporaryDirectory(prefix="dezirclip-receipt-test-") as temp:
            with (patch.dict(os.environ, userns_environment(temp), clear=True),
                  patch.object(userns.sys, "platform", "linux"),
                  patch.object(userns, "SYSCTL_KEY") as key,
                  patch.object(userns, "APPARMOR_LABEL") as label,
                  patch.object(userns.shutil, "which", return_value="/usr/bin/bwrap"),
                  patch.object(userns.subprocess, "run") as execute,
                  patch("builtins.print")):
                key.exists.return_value = True
                key.read_text.side_effect = ["1", "0"]
                label.read_text.return_value = "synthetic-unconfined"
                userns.configure()
                execute.assert_called_once_with(
                    ["sudo", "-n", "sysctl", "-w", "kernel.apparmor_restrict_unprivileged_userns=0"],
                    check=True,
                )
                receipt = Path(temp) / "dezirclip-userns-123-2-tauri.json"
                original = json.loads(receipt.read_text(encoding="utf-8"))
                self.assertEqual(original, {
                    "schema_version": 1, "status": "passed",
                    "identity": {field: os.environ[field] for field in userns.IDENTITY_FIELDS},
                    "key_exists": True, "before": "1", "after": "0",
                })

                key.read_text.side_effect = None
                key.read_text.return_value = "0"
                execute.reset_mock()
                userns.verify()
                execute.assert_called_once_with(
                    [sys.executable, "-I", "-B", "scripts/tests/test_release_identities.py",
                     "ReleaseIdentities.test_real_readonly_directory_requires_the_nested_file_mountpoint", "-v"],
                    check=True,
                )
                execute.reset_mock()

                for field, value in (("GITHUB_RUN_ID", "124"), ("GITHUB_RUN_ATTEMPT", "3"),
                                     ("GITHUB_JOB", "other"), ("GITHUB_SHA", "c" * 40),
                                     ("RUNNER_NAME", "other"), ("RUNNER_ARCH", "ARM64")):
                    with self.subTest(identity_field=field):
                        altered = {**original, "identity": {**original["identity"], field: value}}
                        receipt.write_text(json.dumps(altered), encoding="utf-8")
                        with self.assertRaisesRegex(ValueError, "another run/attempt/job"):
                            userns.verify()
                        execute.assert_not_called()

                for field, value in (("schema_version", True), ("status", "failed"), ("key_exists", 1),
                                     ("before", "unknown"), ("after", "1"), ("padding", "x" * 8192)):
                    with self.subTest(receipt_field=field):
                        receipt.write_text(json.dumps({**original, field: value}), encoding="utf-8")
                        with self.assertRaises(ValueError):
                            userns.verify()
                        execute.assert_not_called()

                receipt.write_text(json.dumps(original), encoding="utf-8")
                key.read_text.return_value = "1"
                with self.assertRaisesRegex(ValueError, "no longer matches"):
                    userns.verify()
                receipt.unlink()
                with self.assertRaisesRegex(ValueError, "bounded userns receipt is missing"):
                    userns.verify()
                execute.assert_not_called()

    def test_disposable_userns_setup_refuses_invalid_identity_before_checking_sysctl(self):
        with tempfile.TemporaryDirectory(prefix="dezirclip-receipt-test-") as temp:
            environment = userns_environment(temp)
            invalid_contexts = (
                ("linux", {}, "Only a disposable Actions Linux runner"),
                ("linux", {**environment, "RUNNER_ENVIRONMENT": "self-hosted"}, "Only a disposable Actions Linux runner"),
                ("win32", environment, "Only a disposable Actions Linux runner"),
                ("linux", {**environment, "GITHUB_RUN_ID": "0"}, "Invalid native job identity"),
                ("linux", {**environment, "GITHUB_RUN_ATTEMPT": "0"}, "Invalid native job identity"),
                ("linux", {**environment, "GITHUB_JOB": "../tauri"}, "Invalid native job identity"),
                ("linux", {**environment, "GITHUB_SHA": "wrong"}, "Invalid native job identity"),
                ("linux", {**environment, "RUNNER_TEMP": ""}, "temporary directory is required"),
            )
            for platform, variables, error in invalid_contexts:
                with (self.subTest(platform=platform, variables=variables),
                      patch.dict(os.environ, variables, clear=True),
                      patch.object(userns.sys, "platform", platform),
                      patch.object(userns, "SYSCTL_KEY") as key,
                      patch.object(userns, "APPARMOR_LABEL") as label,
                      patch.object(userns.subprocess, "run") as execute):
                    for operation in (userns.configure, userns.verify):
                        with self.assertRaisesRegex(ValueError, error):
                            operation()
                    key.exists.assert_not_called()
                    label.read_text.assert_not_called()
                    execute.assert_not_called()

    def test_disposable_userns_setup_checks_readback_before_writing_the_receipt(self):
        cases = ((False, None, None, None), (True, "1", "0", None), (True, "0", "0", None),
                 (True, "1", "1", "prerequisite readback failed"),
                 (True, "unexpected", "0", "Unknown AppArmor userns restriction"))
        for exists, before, after, error in cases:
            with self.subTest(exists=exists, before=before, after=after):
                with tempfile.TemporaryDirectory(prefix="dezirclip-receipt-test-") as temp:
                    with (patch.dict(os.environ, userns_environment(temp), clear=True),
                          patch.object(userns.sys, "platform", "linux"),
                          patch.object(userns, "SYSCTL_KEY") as key,
                          patch.object(userns, "APPARMOR_LABEL") as label,
                          patch.object(userns.subprocess, "run") as execute,
                          patch("builtins.print")):
                        key.exists.return_value = exists
                        key.read_text.side_effect = [before, after]
                        label.read_text.return_value = "synthetic-unconfined"
                        receipt = Path(temp) / "dezirclip-userns-123-2-tauri.json"
                        if error:
                            with self.assertRaisesRegex(ValueError, error):
                                userns.configure()
                            self.assertFalse(receipt.exists())
                        else:
                            userns.configure()
                            saved = json.loads(receipt.read_text(encoding="utf-8"))
                            self.assertEqual((saved["key_exists"], saved["before"], saved["after"]),
                                             (exists, before, after))
                        if exists and before in ("0", "1"):
                            execute.assert_called_once_with(
                                ["sudo", "-n", "sysctl", "-w", "kernel.apparmor_restrict_unprivileged_userns=0"],
                                check=True,
                            )
                        else:
                            execute.assert_not_called()

    @unittest.skipUnless(sys.platform=='linux' and shutil.which('bwrap'),'Real Linux bubblewrap mount control; no product execution')
    def test_real_readonly_directory_requires_the_nested_file_mountpoint(self):
        source=str(Path(identity.__file__).parent)
        inner='''
import errno,json,os,pathlib,sys
sys.path.insert(0,'/fixture-bin')
import guard
proof={'guard':guard.probe(),'namespaces':{name:os.readlink('/proc/self/ns/'+name) for name in ('user','pid','net','ipc','uts','mnt')}}
try:pathlib.Path('/fixture-bin/refuse-write').write_bytes(b'synthetic')
except OSError as error:
    assert error.errno==errno.EROFS
    proof['readonly_tree']=True
else:raise AssertionError('Fixture tree became writable')
print(json.dumps(proof))
'''
        script='''
import json,os,pathlib,subprocess,sys,tempfile
sys.path.insert(0,sys.argv[1])
import release_identity_guard as guard
proof={'guard':guard.install(),'mounts':[],'parent_namespaces':{name:os.readlink('/proc/self/ns/'+name) for name in ('user','pid','net','ipc','uts','mnt')}}
with tempfile.TemporaryDirectory(prefix='dezirclip-receipt-mount-') as temp:
    root=pathlib.Path(temp)
    (root/'guard.py').write_bytes((pathlib.Path(sys.argv[1])/'release_identity_guard.py').read_bytes())
    for prepared in (False,True):
        if prepared:(root/'WebKitWebDriver').open('xb').close()
        command=['bwrap','--unshare-all','--die-with-parent','--new-session','--clearenv','--ro-bind','/usr','/usr','--ro-bind','/lib','/lib','--proc','/proc','--dev','/dev']
        if pathlib.Path('/lib64').exists():command+=['--ro-bind','/lib64','/lib64']
        command+=['--ro-bind',str(root),'/fixture-bin','--ro-bind','/usr/bin/true','/fixture-bin/WebKitWebDriver','/usr/bin/python3','-I','-B','-c',sys.argv[2]]
        result=subprocess.run(command,capture_output=True,text=True,timeout=10)
        proof['mounts'].append({'prepared':prepared,'returncode':result.returncode,'stderr':result.stderr,'stdout':result.stdout})
print(json.dumps(proof))
'''
        result=subprocess.run([sys.executable,'-I','-B','-c',script,source,inner],capture_output=True,text=True,timeout=25)
        self.assertEqual(result.returncode,0,result.stderr)
        proof=json.loads(result.stdout);self.assertEqual(proof['guard']['status'],'passed')
        missing,prepared=proof['mounts']
        self.assertNotEqual(missing['returncode'],0);self.assertIn('Read-only file system',missing['stderr'])
        self.assertEqual(prepared['returncode'],0,prepared['stderr'])
        inside=json.loads(prepared['stdout']);self.assertTrue(inside['readonly_tree'])
        self.assertEqual(inside['guard']['status'],'passed')
        self.assertTrue(all(proof['parent_namespaces'][name]!=value for name,value in inside['namespaces'].items()))
        print('DEZIRCLIP_RELEASE_MOUNT_BOUNDARY '+json.dumps(proof),flush=True)

    @unittest.skipUnless(sys.platform=='linux','Native Linux credential guard only; no product execution')
    def test_native_guard_is_inherited_by_a_child_with_only_safe_invalid_probes(self):
        source=str(Path(identity.__file__).parent)
        nested='import sys,json;sys.path.insert(0,'+repr(source)+');import release_identity_guard as g;print(json.dumps(g.probe()))'
        script='import sys,json,subprocess;sys.path.insert(0,'+repr(source)+');import release_identity_guard as g;outer=g.install();inner=json.loads(subprocess.check_output([sys.executable,"-I","-B","-c",'+repr(nested)+'],text=True));print(json.dumps({"outer":outer,"inner":inner}))'
        result=subprocess.run([sys.executable,'-I','-B','-c',script],capture_output=True,text=True,timeout=15)
        self.assertEqual(result.returncode,0,result.stderr)
        proof=json.loads(result.stdout)
        for name in ('outer','inner'):
            self.assertEqual(proof[name]['status'],'passed')
            self.assertTrue(all(call['errno']==1 and call['result']==-1 for call in proof[name]['calls']))

    def test_child_logs_are_bounded_and_deadlines_reject_without_product_execution(self):
        with tempfile.TemporaryDirectory(prefix='dezirclip-receipt-test-') as temp:
            root=Path(temp)
            with self.assertRaisesRegex(ValueError,'output exceeds bound'):
                identity.run([sys.executable,'-I','-c','import sys;sys.stderr.write("x"*(9*1024*1024))'],root,'overflow')
            self.assertLessEqual((root/'overflow.stderr.log').stat().st_size,8*1024*1024)
            with self.assertRaisesRegex(ValueError,'execution deadline'):
                identity.run([sys.executable,'-I','-c','import time;time.sleep(5)'],root,'deadline',timeout=.1)

    def test_windows_product_environment_drops_actions_and_publishing_credentials(self):
        with tempfile.TemporaryDirectory(prefix='dezirclip-receipt-test-') as temp,patch.dict(os.environ,{'RUNNER_TEMP':temp,'GH_TOKEN':'synthetic-do-not-forward','ACTIONS_RUNTIME_TOKEN':'synthetic-do-not-forward'},clear=True):
            env=windows_environment(Path(temp))
            self.assertNotIn('GH_TOKEN',env);self.assertNotIn('ACTIONS_RUNTIME_TOKEN',env)
            self.assertTrue(Path(env['APPDATA']).resolve().is_relative_to(Path(temp).resolve()))

    def test_installed_release_and_candidate_require_their_own_schema(self):
        migration = identity.ROOT / 'crates/dzc-core/src/infrastructure/repository/migrations.rs'
        schema = re.search(r'pub const SUPPORTED_SCHEMA_VERSION: i32 = (\d+);',
                           migration.read_text(encoding='utf-8'))
        self.assertIsNotNone(schema)
        self.assertEqual(identity.release_schema(VERSION), int(schema.group(1)))
        for version, expected in [('0.2.0-rc5', 24), ('0.2.0', 24), ('0.3.3', 24), ('0.4.0-rc.1', 25), (VERSION, int(schema.group(1)))]:
            for role in ['cli', 'service']:
                with self.subTest(version=version, role=role):
                    data = info(role, 'linux-aarch64')
                    data.update(component_version=version, build_id=version+'@'+REVISION, database_schema_version=expected)
                    for component in data['linked_components']:
                        component['version'] = version
                    identity.validate_info(data, role, 'linux-aarch64', REVISION, version=version)
                    data['database_schema_version'] = 24 if expected == 25 else 25
                    with self.assertRaisesRegex(ValueError, 'BuildInfo schema differs'):
                        identity.validate_info(data, role, 'linux-aarch64', REVISION, version=version)

    def test_actual_schema_inventory_source_and_types_are_required(self):
        for target in identity.TARGETS:
            for role in identity.ROLES:
                identity.validate_info(info(role,target),role,target,REVISION,version=VERSION)
                changes=[('source_revision','c'*40),('build_id','unrelated'),('database_schema_version',True),('database_schema_version',23),('metadata_version',True),('source_state','modified_checkout'),('target','other'),('protocol_version',{'major':True,'minor':0}),('linked_components',[])]
                for name,value in changes:
                    malformed=info(role,target);malformed[name]=value
                    with self.subTest(target=target,role=role,field=name),self.assertRaises(ValueError):identity.validate_info(malformed,role,target,REVISION,version=VERSION)
                malformed=info(role,target);malformed['linked_components'][-1]=copy.deepcopy(malformed['linked_components'][0])
                with self.assertRaises(ValueError):identity.validate_info(malformed,role,target,REVISION,version=VERSION)

    def test_windows_replay_keeps_historical_pin_and_requires_exact_explicit_arm64_seal(self):
        target = 'windows-aarch64'
        previous, pinned = identity.WINDOWS_REPLAY_VERSIONS[target]
        environment = {'GITHUB_EVENT_NAME': 'workflow_dispatch'}
        receipt = {'origin': 'published-replay', 'tag': pinned, 'source_revision': REVISION,
                   'current': {'tag': pinned, 'source_revision': REVISION}, 'previous': {'tag': previous}}
        identity.require_windows_published_replay(receipt, target, environment)
        explicit = 'v0.4.0-beta.2'
        receipt.update(tag=explicit, current={'tag': explicit, 'source_revision': REVISION})
        with self.assertRaisesRegex(ValueError, 'Invalid pinned'):
            identity.require_windows_published_replay(receipt, target, environment)

        receipt['published_seal'] = {'release_id': 90, 'run_id': 7001, 'run_attempt': 1, 'id': 10,
                                     'original_seal_job_id': 9000, 'sha256': DIGEST}
        environment.update(DZC_PUBLISHED_REPLAY_TAG=explicit, DZC_PUBLISHED_REPLAY_RUN='7001',
                           DZC_PUBLISHED_REPLAY_ATTEMPT='1')
        with self.assertRaisesRegex(ValueError, 'Invalid read-only'):
            identity.require_windows_published_replay(receipt, target, environment)
        receipt['previous']['tag'] = 'v0.3.3'
        identity.require_windows_published_replay(receipt, target, environment)
        for name, value in [('DZC_PUBLISHED_REPLAY_TAG', pinned), ('DZC_PUBLISHED_REPLAY_RUN', ''),
                            ('DZC_PUBLISHED_REPLAY_ATTEMPT', '2')]:
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, 'Invalid verified'):
                identity.require_windows_published_replay(receipt, target, {**environment, name: value})
        with tempfile.TemporaryDirectory() as temporary, patch.dict(os.environ, environment, clear=True):
            isolated = windows_environment(Path(temporary))
            for name, value in environment.items():
                self.assertEqual(isolated.get(name), value)

        for tag in ('v0.3.3', 'v0.4.0-rc.1', 'v0.4.0', 'v1.0.0'):
            with self.subTest(tag=tag):
                environment['DZC_PUBLISHED_REPLAY_TAG'] = receipt['tag'] = receipt['current']['tag'] = tag
                receipt['previous']['tag'] = previous if tag == 'v0.3.3' else 'v0.3.3'
                identity.require_windows_published_replay(receipt, target, environment)
                receipt['previous']['tag'] = 'v0.3.2'
                with self.assertRaisesRegex(ValueError, 'Invalid read-only'):
                    identity.require_windows_published_replay(receipt, target, environment)

    def test_native_target_rejects_cross_runner_and_wrong_pe_machine(self):
        with patch.dict(os.environ,{},clear=True):
            identity.native_target('windows-aarch64','ARM64','Windows')
            with self.assertRaises(ValueError):identity.native_target('windows-aarch64','AMD64','Windows')
        with tempfile.TemporaryDirectory(prefix='dezirclip-receipt-test-') as temp:
            data=bytearray(128);data[:2]=b'MZ';struct.pack_into('<I',data,60,64);data[64:68]=b'PE\0\0';struct.pack_into('<H',data,68,0xaa64);struct.pack_into('<H',data,88,0x20b)
            path=Path(temp)/'synthetic.exe';path.write_bytes(data)
            identity.inspect_machine(path,'windows-aarch64')
            with self.assertRaises(ValueError):identity.inspect_machine(path,'windows-x86_64')

    def test_paths_and_squashfs_offsets_fail_closed(self):
        for name in ('../escape','/absolute','C:/absolute','a\\b','a/../b','a//b'):
            with self.assertRaises(ValueError):identity.safe_member(name)
        with tempfile.TemporaryDirectory(prefix='dezirclip-receipt-test-') as temp:
            path=Path(temp)/'synthetic.AppImage';data=bytearray(512);data[128:132]=b'hsqs';struct.pack_into('<HH',data,156,4,0);struct.pack_into('<Q',data,168,96);path.write_bytes(data)
            self.assertEqual(squashfs_offset(path),128)
            data[256:352]=data[128:224];path.write_bytes(data)
            with self.assertRaises(ValueError):squashfs_offset(path)

    def test_current_release_unpack_rejects_flatpak_without_running_package_tools(self):
        with tempfile.TemporaryDirectory() as directory, patch('release_identity_packages.run') as run:
            root = Path(directory)
            with self.assertRaisesRegex(ValueError, 'Unsupported final package'):
                unpack(root / 'historical.flatpak', root / 'unpacked', root)
            run.assert_not_called()

    def test_bpf_denies_all_credential_calls_and_foreign_abis(self):
        for machine,(audit,numbers,getpid) in guard.ARCH.items():
            for number in numbers:self.assertEqual(evaluate(machine,audit,number),0x50001)
            self.assertEqual(evaluate(machine,audit,getpid),0x7fff0000)
            self.assertEqual(evaluate(machine,audit^1,getpid),0x80000000)
            if machine=='x86_64':
                for number in numbers:self.assertEqual(evaluate(machine,audit,number|0x40000000),0x50001)

if __name__=='__main__':unittest.main()
