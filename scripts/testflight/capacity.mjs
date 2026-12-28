import { pathToFileURL } from 'node:url';

// One approved Vendor build only. Never restart a signing or submission job.
const id = 52200169289;
export function retryable(run, jobs, annotations) {
  const [job] = jobs;
  return run.id === id && run.head_branch === 'main' && run.event === 'workflow_dispatch' &&
    run.name === 'Fe3dr Mobile - GitHub Build' && run.head_sha === '0143bf9ae73e59d32dafa577badb40623c42c20b' &&
    run.status === 'completed' && run.conclusion === 'failure' && run.run_attempt < 12 &&
    jobs.length === 1 && job.name === 'Build mobile-vendor (ios)' &&
    job.labels.length === 1 && job.labels[0] === 'xcode-27' && !job.runner_name &&
    job.steps?.length === 0 && annotations.some(a =>
      a.message === 'The job was not acquired by Runner of type hosted even after multiple attempts');
}

async function github(path, method='GET') {
  const response = await fetch('https://api.github.com/repos/tesserix/Home-Chef-App/'+path,{
    method,redirect:'error',headers:{authorization:'Bearer '+process.env.GH_TOKEN}
  });
  if (!response.ok) throw Error('GitHub '+response.status);
  if (method==='GET') return response.json();
}

async function monitor() {
  const path = 'actions/runs/'+id;
  let retried = 0;
  for (let tick = 0; tick < 200; tick++) {
    const run = await github(path);
    const {jobs} = await github(path+'/attempts/'+run.run_attempt+'/jobs');
    console.log('Attempt',run.run_attempt,run.status,run.conclusion);
    if (jobs.some(j => j.runner_name || j.steps?.length)) return;
    if (run.status === 'completed' && run.run_attempt !== retried) {
      if (jobs.length !== 1) throw Error('Unexpected job count');
      const annotations = await github('check-runs/'+jobs[0].id+'/annotations');
      if (!retryable(run,jobs,annotations)) throw Error('Automatic retry stopped');
      await github(path+'/rerun','POST');
      retried = run.run_attempt;
    }
    await new Promise(resolve => setTimeout(resolve,60000));
  }
  throw Error('Capacity window exceeded');
}
if (import.meta.url === pathToFileURL(process.argv[1]).href) await monitor();
