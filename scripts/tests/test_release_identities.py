"""Synthetic release receipt validation only; no product, installer or clipboard runs."""
import ast
import copy
import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import tempfile
import textwrap
from types import SimpleNamespace
import unittest
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parents[1]))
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
    return {'metadata_version':1,'component':role,'component_version':VERSION,'build_id':VERSION+'@'+REVISION,'source_revision':REVISION,'source_state':'verified_checkout','revision_origin':'explicit_checkout','target':identity.TARGETS[target],'protocol_version':{'major':1,'minor':0},'database_schema_version':24,'linked_components':[{'component':name,'version':VERSION} for name in names]}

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

def workflow_python_block(source,name):
    step=source.split('      - name: '+name+'\n',1)[1]
    script=step.split('        run: |\n',1)[1]
    lines=[]
    for line in script.splitlines():
        if line.strip() and not line.startswith('          '):
            break
        lines.append(line)
    return textwrap.dedent('\n'.join(lines)).rstrip()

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

    def test_workflow_python_block_stops_at_any_following_step_or_job(self):
        script='      - name: Selected check\n        shell: python\n        run: |\n          value = 1\n          if value:\n              print(value)\n'
        expected='value = 1\nif value:\n    print(value)'
        for suffix in ('\n      - name: Another step\n        run: forbidden()\n',
                       '\n  newly-added-job:\n    runs-on: windows-latest\n    steps:\n      - name: Another check\n        run: forbidden()\n', ''):
            with self.subTest(suffix=suffix):
                actual=workflow_python_block(script+suffix,'Selected check')
                self.assertEqual(actual,expected)
                ast.parse(actual)

    def test_final_mount_step_requires_the_original_run_receipt_and_only_reads_sysctl(self):
        source=(identity.ROOT/'.github/workflows/ci.yml').read_text(encoding='utf-8')
        early=workflow_python_block(source,'Permit private user namespaces on disposable Linux runner')
        late=workflow_python_block(source,'Verify actual private Linux release receipt mounts')
        with tempfile.TemporaryDirectory(prefix='dezirclip-receipt-test-') as temp:
            root=Path(temp);concrete=type(root)
            environment={'GITHUB_ACTIONS':'true','RUNNER_ENVIRONMENT':'github-hosted','RUNNER_TEMP':temp,'GITHUB_RUN_ID':'123','GITHUB_RUN_ATTEMPT':'2','GITHUB_JOB':'tauri','GITHUB_SHA':REVISION,'RUNNER_NAME':'synthetic-runner','RUNNER_ARCH':'X64'}
            current=['1','0'];key=SimpleNamespace(exists=lambda:True,read_text=lambda:current.pop(0) if len(current)>1 else current[0])
            label=SimpleNamespace(read_text=lambda:'synthetic-unconfined')
            def path(name):
                if str(name)=='/proc/sys/kernel/apparmor_restrict_unprivileged_userns':return key
                if str(name)=='/proc/self/attr/current':return label
                return concrete(name)
            with patch.dict(os.environ,environment,clear=True),patch('sys.platform','linux'),patch('pathlib.Path',side_effect=path),patch('shutil.which',return_value='/usr/bin/bwrap'),patch('subprocess.run') as execute,patch('builtins.print'):
                exec(early,{})
                execute.assert_called_once_with(['sudo','-n','sysctl','-w','kernel.apparmor_restrict_unprivileged_userns=0'],check=True)
                receipt=root/'dezirclip-userns-123-2-tauri.json';original=json.loads(receipt.read_text())
                execute.reset_mock();exec(late,{})
                execute.assert_called_once()
                self.assertNotIn('sudo',execute.call_args.args[0])
                for field,value in (('GITHUB_RUN_ID','124'),('GITHUB_RUN_ATTEMPT','3'),('GITHUB_JOB','other'),('GITHUB_SHA','c'*40),('RUNNER_NAME','other'),('RUNNER_ARCH','ARM64')):
                    altered=copy.deepcopy(original);altered['identity'][field]=value;receipt.write_text(json.dumps(altered));execute.reset_mock()
                    with self.subTest(field=field),self.assertRaises(AssertionError):exec(late,{})
                    execute.assert_not_called()
                for field,value in (('schema_version',True),('status','failed'),('key_exists',1),('before','unknown'),('after','1'),('padding','x'*8192)):
                    altered=copy.deepcopy(original);altered[field]=value;receipt.write_text(json.dumps(altered));execute.reset_mock()
                    with self.subTest(field=field),self.assertRaises(AssertionError):exec(late,{})
                    execute.assert_not_called()
                receipt.write_text(json.dumps(original));current[0]='1';execute.reset_mock()
                with self.assertRaises(AssertionError):exec(late,{})
                execute.assert_not_called();receipt.unlink()
                with self.assertRaises(AssertionError):exec(late,{})
                execute.assert_not_called()

    def test_disposable_userns_setup_refuses_local_execution_and_checks_readback(self):
        workflow = (identity.ROOT / '.github/workflows/ci.yml').read_text(encoding='utf-8')
        setup = workflow_python_block(workflow, 'Permit private user namespaces on disposable Linux runner')
        setup = setup.split('# Retain this run', 1)[0].rstrip()
        for environment in ({},{'GITHUB_ACTIONS':'true','RUNNER_ENVIRONMENT':'self-hosted'}):
            with patch.dict(os.environ,environment,clear=True),patch('sys.platform','linux'),patch('subprocess.run') as mutate,patch('pathlib.Path') as path:
                with self.assertRaises(AssertionError):exec(setup,{})
                mutate.assert_not_called();path.assert_not_called()
        for exists,before,after,passes in ((False,None,None,True),(True,'1','0',True),(True,'0','0',True),(True,'1','1',False),(True,'unexpected','0',False)):
            key=SimpleNamespace(exists=lambda:exists,read_text=lambda:next(values))
            values=iter((before,after))
            label=SimpleNamespace(read_text=lambda:'synthetic-unconfined')
            with patch.dict(os.environ,{'GITHUB_ACTIONS':'true','RUNNER_ENVIRONMENT':'github-hosted'},clear=True),patch('sys.platform','linux'),patch('pathlib.Path',side_effect=lambda name:key if name.endswith('apparmor_restrict_unprivileged_userns') else label),patch('subprocess.run') as mutate,patch('builtins.print'):
                if passes:exec(setup,{})
                else:
                    with self.assertRaises(AssertionError):exec(setup,{})
                if exists and before in ('0','1'):mutate.assert_called_once_with(['sudo','-n','sysctl','-w','kernel.apparmor_restrict_unprivileged_userns=0'],check=True)
                else:mutate.assert_not_called()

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
