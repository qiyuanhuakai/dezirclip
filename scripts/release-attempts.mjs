// A rerun only creates new jobs for the selected work and its dependants.
// Read attempts by number so later reruns cannot change an old seal. Resolve
// by job name, never by the newest artifact that happens to still exist.
export function effectiveJobs(attempt, required, readAttempt) {
  const selected = new Map();
  const ids = new Set();
  for (let n = Number(attempt); n >= 1; --n) {
    for (const job of readAttempt(n)) {
      if (n !== Number(attempt) && !required.includes(job.name)) continue;
      // Failed, skipped and cancelled replacements supersede earlier successes.
      if (selected.has(job.name)) continue;
      if (ids.has(job.id)) throw new Error('Duplicated job ID across release attempts');
      selected.set(job.name, job);
      ids.add(job.id);
    }
    if (required.every(name => selected.has(name))) break;
  }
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
