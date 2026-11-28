// Keep Claude's final answer while surfacing permission failures that its text
// output hides. The provider's raw event stream can contain prompts, source
// code, and credentials, so never forward it to bridgectl or Job logs.
'use strict';

const { spawn } = require('node:child_process');
const readline = require('node:readline');
const { claudeUsage, safeReview, usageLine, zeroedExecutionFailure } = require('./provider-usage');
const { createReadTracker, readsLine } = require('./provider-reads');

const claude = '/app/node_modules/@anthropic-ai/claude-code/bin/claude.exe';
const allowed = [
  'Read', 'Glob', 'Grep',
  'Bash(git diff)', 'Bash(git diff *)',
  'Bash(git show)', 'Bash(git show *)',
  'Bash(git log)', 'Bash(git log *)',
  'Bash(git status)', 'Bash(git status *)',
  'Bash(git ls-files)', 'Bash(git ls-files *)',
  'Bash(git rev-parse *)', 'Bash(git merge-base *)',
  'Bash(git rev-list *)', 'Bash(git cat-file -p *)',
  'Bash(git branch --show-current)',
].join(',');
const disallowed = [
  'Bash(git diff *--output*)', 'Bash(git log *--output*)', 'Bash(git show *--output*)',
  'Bash(git diff *--ext-diff*)', 'Bash(git log *--ext-diff*)', 'Bash(git show *--ext-diff*)',
].join(',');

function commandKind(input) {
  if (typeof input !== 'string') return 'unknown command';
  const parts = input.trim().split(/\s+/).slice(0, 12);
  const compound = /[;&|`$()<>]/.test(input) ? ' [compound or redirected]' : '';
  if (parts[0] !== 'git') return `other command: ${/^[a-z][a-z-]*$/.test(parts[0]) ? parts[0] : '<masked>'}${compound}`;
  let pos = 1;
  let prefix = 'git';
  if (parts[pos] === '-C') { prefix += ' -C <dir>'; pos += 2; }
  const verb = /^[a-z][a-z-]*$/.test(parts[pos] || '') ? parts[pos] : '<masked>';
  const args = parts.slice(pos + 1).map(arg => {
    if (/^--[a-z][a-z-]*$/.test(arg) || /^-[a-zA-Z]+$/.test(arg)) return arg;
    if (/^(HEAD|main|origin\/HEAD|[0-9a-f]{40})$/.test(arg)) return arg.length === 40 ? '<sha>' : arg;
    return '<arg>';
  });
  return `${prefix} ${verb}${args.length ? ' ' + args.join(' ') : ''}${compound}`;
}

function gitDenialReason(command) {
  if (typeof command !== 'string' || !/^\s*git\s/.test(command)) return '';
  const reasons = [];
  if (/[;&|`$()<>\n]/.test(command)) reasons.push('compound command or redirection does not match a single Git allow rule');
  if (/^\s*git\s+-C\s/.test(command)) reasons.push('git -C prefix does not match the Git allowlist');
  return reasons.join('; ');
}

function denialSummary(denials, confirmed = true) {
  if (!Array.isArray(denials) || denials.length === 0) return '';
  const kinds = new Map();
  for (const denial of denials.slice(0, 20)) {
    const kind = denial?.tool_name === 'Bash'
      ? [commandKind(denial?.tool_input?.command), gitDenialReason(denial?.tool_input?.command)].filter(Boolean).join(' — ')
      : String(denial?.tool_name || 'unknown tool').slice(0, 32);
    kinds.set(kind, (kinds.get(kind) || 0) + 1);
  }
  const details = [...kinds].map(([kind, count]) => `${kind} (${count})`).join(', ');
  return confirmed
    ? `Claude denied ${denials.length} tool call(s); permission mode: dontAsk; Git allowlist: scripts/claude-review-adapter.js. ${details}.`
    : `${denials.length} tool error(s) mentioned permissions: ${details}. Inspect the provider tool result and filesystem access.`;
}

function stderrKind(stderr) {
  if (/unknown (option|argument|flag)|invalid option/i.test(stderr)) return 'CLI_FLAG_ERROR';
  if (/not logged in|unauthorized|api error: 401|invalid_grant/i.test(stderr)) return 'AUTH_ERROR';
  if (/permission denied|EACCES/i.test(stderr)) return 'FILE_PERMISSION_ERROR';
  if (/ENOENT|no such file or directory/i.test(stderr)) return 'FILE_NOT_FOUND';
  return stderr ? 'OTHER_STDERR_ERROR' : '';
}

function createCollector(root = process.cwd()) {
  const tracker = createReadTracker(root);
  // Tool calls awaiting a result. A read counts only once it succeeded: dontAsk
  // denies most non-git Bash commands, and a denied read examined nothing.
  const pending = new Map();
  let finalResult;
  let denials = [];
  let error = '';
  let resultEvent;
  let damagedStream = false;
  const tools = new Map();
  const deniedResults = [];
  const allDenials = () => denials.length ? denials : deniedResults;
  return {
    accept(line) {
      if (line.length > 2 * 1024 * 1024) { damagedStream = true; return; }
      let event;
      try { event = JSON.parse(line); } catch { if (line.trim()) damagedStream = true; return; }
      if (!event || typeof event !== 'object') return;
      if (event.type === 'assistant') {
        for (const item of Array.isArray(event.message?.content) ? event.message.content : []) {
          if (item?.type === 'tool_use' && item.id && tools.size < 100) {
            tools.set(item.id, { tool_name: item.name, tool_input: item.input });
          }
          if (item?.type === 'tool_use' && item.id && (item.name === 'Read' || item.name === 'Bash') && pending.size < 1000) {
            pending.set(item.id, { name: item.name, input: item.input });
          }
        }
      }
      if (event.type === 'user') {
        for (const item of Array.isArray(event.message?.content) ? event.message.content : []) {
          if (item?.type === 'tool_result' && pending.has(item.tool_use_id)) {
            const call = pending.get(item.tool_use_id);
            pending.delete(item.tool_use_id);
            if (!item.is_error && call.name === 'Read') tracker.readFile(call.input?.file_path);
            if (!item.is_error && call.name === 'Bash') tracker.command(call.input?.command);
          }
          if (item?.type === 'tool_result' && item.is_error && tools.has(item.tool_use_id)
              && /permission|denied|not allowed/i.test(String(item.content).slice(0, 2000))) {
            deniedResults.push(tools.get(item.tool_use_id));
          }
        }
      }
      if (event.type === 'result') {
        if (!zeroedExecutionFailure(event)) resultEvent = event;
        if (typeof event.result === 'string') finalResult = event.result;
        if (Array.isArray(event.permission_denials)) denials = event.permission_denials;
        if (event.is_error) error = String(event.subtype || 'provider error').slice(0, 80);
      }
    },
    output() {
      const incomplete = !finalResult || /^\s*bosun-review:\s*incomplete\s*$/im.test(finalResult);
      const summary = incomplete || error
        ? denialSummary(denials.length ? denials : deniedResults, denials.length > 0)
        : '';
      // Bosun bounds incomplete-review reasons to their first 500 characters.
      return safeReview([summary, finalResult || ''].filter(Boolean).join('\n\n'));
    },
    incomplete() { return !finalResult || /^\s*bosun-review:\s*incomplete\s*$/im.test(finalResult); },
    recoverableGitDenial() { return allDenials().some(denial =>
      denial?.tool_name === 'Bash' && Boolean(gitDenialReason(denial?.tool_input?.command))); },
    usage(incomplete = false) { return claudeUsage(resultEvent, incomplete || Boolean(error) || damagedStream); },
    reads() { return tracker.record('claude', 'tool_calls'); },
    failed() { return Boolean(error || !finalResult); },
    error() { return error; },
  };
}

const usageFields = [
  'input_tokens', 'cached_input_tokens', 'cache_write_input_tokens',
  'cache_write_30m_tokens', 'cache_write_12h_tokens', 'output_tokens',
  'reasoning_output_tokens', 'total_tokens', 'turns', 'provider_reported_cost_usd',
];

function combinedUsage(attempts) {
  if (attempts.length === 1) return attempts[0];
  const merged = { source: 'claude', model: null };
  const add = (left, right, field) => {
    if (typeof left !== 'number' || typeof right !== 'number') return null;
    const value = left + right;
    return field === 'provider_reported_cost_usd'
      ? (Number.isFinite(value) ? value : null)
      : (Number.isSafeInteger(value) ? value : null);
  };
  for (const field of usageFields) {
    merged[field] = attempts.reduce((total, attempt) => add(total, attempt[field], field), 0);
  }
  const models = new Map();
  if (attempts.every(attempt => Array.isArray(attempt.model_usage))) {
    for (const attempt of attempts) for (const model of attempt.model_usage) {
      const previous = models.get(model.model);
      if (!previous) { models.set(model.model, { ...model }); continue; }
      for (const field of usageFields) {
        previous[field] = add(previous[field], model[field], field);
      }
      if (previous.cost_basis !== model.cost_basis) previous.cost_basis = 'unknown';
      if (previous.cost_basis === 'unknown') previous.provider_reported_cost_usd = null;
    }
    merged.model_usage = [...models.values()];
    if (merged.model_usage.length === 1) merged.model = merged.model_usage[0].model;
    if (merged.model_usage.some(model => model.cost_basis === 'unknown')) merged.provider_reported_cost_usd = null;
  }
  merged.status = attempts.every(attempt => attempt.status === 'available') ? 'available'
    : attempts.every(attempt => attempt.status === 'missing') ? 'missing' : 'partial';
  return merged;
}

const retryInstruction = 'A previous attempt could not review because a Git tool call was denied. ' +
  'Run one Git command per Bash call. Do not use &&, ;, pipes, redirects, or git -C. ' +
  'The working directory is already the repository root. If a Git call is denied, ' +
  'retry it as a simple allowed command and continue the review.\n\n';

async function runReview(prompts, startAttempt) {
  const first = await startAttempt(prompts);
  if (first.code !== 0 || first.startFailed || !first.collector.incomplete()
      || !first.collector.recoverableGitDenial()) {
    return { ...first, usages: [first.collector.usage(first.code !== 0 || first.collector.failed())] };
  }
  const second = await startAttempt([retryInstruction + prompts.join('\n')]);
  return { ...second, usages: [first.collector.usage(true), second.collector.usage(second.code !== 0 || second.collector.failed())] };
}

function runAttempt(prompts) {
  return new Promise(resolve => {
    const child = spawn(claude, claudeArgs(prompts), { stdio: ['ignore', 'pipe', 'pipe'] });
    const collector = createCollector();
    let stderr = '';
    let startFailed = false;
    child.stderr.on('data', chunk => { stderr = (stderr + chunk.toString()).slice(-2048); });
    const forwardSignal = signal => child.kill(signal);
    for (const signal of ['SIGTERM', 'SIGINT']) process.on(signal, forwardSignal);
    const lines = readline.createInterface({ input: child.stdout });
    lines.on('line', line => collector.accept(line));
    child.on('error', () => { startFailed = true; });
    child.on('close', code => {
      for (const signal of ['SIGTERM', 'SIGINT']) process.off(signal, forwardSignal);
      resolve({ collector, code, stderr, startFailed });
    });
  });
}

// effort is the worker's normalized BOSUN_REVIEW_EFFORT (#95): "deep" raises
// Claude's effort level; anything else keeps the provider's default.
function claudeArgs(prompts, effort = process.env.BOSUN_REVIEW_EFFORT) {
  return [
    '--print', '--output-format', 'stream-json', '--verbose',
    '--no-session-persistence', '--permission-mode', 'dontAsk',
    '--tools', 'Read,Glob,Grep,Bash', '--allowedTools', allowed,
    '--disallowedTools', disallowed,
    ...(effort === 'deep' ? ['--effort', 'high'] : []),
    '--', ...prompts,
  ];
}

if (require.main === module) {
  runReview(process.argv.slice(2), runAttempt).then(({ collector, code, stderr, startFailed, usages }) => {
    process.stdout.write(usageLine(combinedUsage(usages)));
    process.stdout.write(readsLine(collector.reads()));
    if (startFailed) process.stdout.write('Claude executable could not start\n');
    const output = collector.output();
    if (output) process.stdout.write(output + '\n');
    if (collector.failed() || code !== 0) {
      process.stdout.write(`Claude stream failed: ${collector.error() || `exit ${code}`}; stderr category: ${stderrKind(stderr) || 'none'}\n`);
      process.exitCode = 1;
    }
  });
}

module.exports = { commandKind, denialSummary, createCollector, stderrKind, claudeArgs, runReview, combinedUsage };
