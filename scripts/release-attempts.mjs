// GitHub may omit retained jobs or copy them into the new attempt with a
// fresh check ID. In the latter case the execution predates the new check.
// Only the original job owns the artifact, even after several such copies.
function copiedExecution(job) {
  return job.status === 'completed' && Date.parse(job.started_at) < Date.parse(job.created_at)
    && Date.parse(job.completed_at) <= Date.parse(job.created_at);
}

// Read numbered attempts so future reruns cannot change a previous seal.
export function effectiveJobs(attempt, required, readAttempt) {
  const selected = new Map();
  const copies = new Map();
  const ids = new Set();
  for (let n = Number(attempt); n >= 1; --n) {
    for (const job of readAttempt(n)) {
      if (n !== Number(attempt) && !required.includes(job.name)) continue;
      // Failed, skipped and cancelled replacements supersede earlier successes.
      if (selected.has(job.name)) continue;
      if (ids.has(job.id)) throw new Error('Duplicated job ID across release attempts');
      ids.add(job.id);
      const copy = copies.get(job.name);
      if (copy && ['status', 'conclusion', 'runner_id', 'started_at', 'completed_at'].some(k => copy[k] !== job[k])) {
        throw new Error('Retained release job conflicts with its original execution: ' + job.name);
      }
      if (required.includes(job.name) && copiedExecution(job)) {
        copies.set(job.name, job);
        continue;
      }
      copies.delete(job.name);
      selected.set(job.name, job);
    }
    if (required.every(name => selected.has(name))) break;
  }
  if (copies.size) throw new Error('Missing original release job: ' + [...copies.keys()].join(', '));
  return [...selected.values()];
}

// Historical one-attempt receipts omit the per-job origin.
export function jobOrigin(run, name) {
  const job = run.jobs.find(entry => entry.name === name);
  if (!job) throw new Error('Missing release producer: ' + name);
  return { run_id: job.run_id ?? run.run_id, run_attempt: job.run_attempt ?? run.run_attempt };
}

export function reportMatches(run, name, report) {
  const origin = jobOrigin(run, name);
  return report?.run_id === origin.run_id && report.run_attempt === origin.run_attempt;
}

export function partitionReports(inputs, runId) {
  const reports = inputs.filter(input => input.report);
  const local = reports.filter(input => !input.run_id || input.run_id === runId);
  const inherited = reports.filter(input => input.run_id && input.run_id !== runId);
  const ids = group => group.map(input => input.artifact_id).join(',');
  if (!inherited.length) return { report_ids: ids(reports) };
  if (local.length !== 1 || inherited.length !== 6 || new Set(inherited.map(input => input.run_id)).size !== 1) {
    throw new Error('Unexpected preview report producers');
  }
  return { report_ids: ids(reports), local_ids: ids(local),
    upstream_run: inherited[0].run_id, upstream_ids: ids(inherited) };
}
