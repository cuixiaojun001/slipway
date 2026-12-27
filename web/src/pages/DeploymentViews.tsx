import { useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type MouseEvent, type PointerEvent, type ReactNode } from "react";
import { Activity, ArrowLeft, Check, ChevronDown, ChevronRight, Clock, LoaderCircle, Rocket, RotateCcw, Terminal, Upload, X } from "lucide-react";
import { navigate, relativeTime, streamLogs, type Deployment, type Project } from "../api";
import { RepoLink, repoIdentity } from "../components/ProjectIdentity";
import { errorText, locale, tr } from "../i18n";
import { runtimeLogs, type RuntimeSnapshot } from "../logs";
import { projectPath } from "../routes";
import "./deployments.css";

type Props = {
  project: Project;
  deployments: Deployment[];
  section: "overview" | "deployments" | "logs";
  deployment?: string;
  onRollback: (id: number) => void;
  reload: () => void;
};

type Origin = Props["section"];

function follow(e: MouseEvent<HTMLAnchorElement>) {
  if (e.button || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey) return false;
  e.preventDefault();
  return true;
}

// Keep control state on the originating history entry, including for browser Back.
function remember(values: Record<string, unknown>) {
  history.replaceState({ ...history.state, ...values }, "");
}

function VersionLink({ name, item, from, kind, children, title }: {
  name: string; item: Deployment; from: Origin; kind: "record" | "marker" | "version";
  children: ReactNode; title?: string;
}) {
  const href = projectPath(name, "deployments") + "/" + item.id;
  const id = `dv-${kind}-${item.id}`;
  return (
    <a id={id} className={`dv-${kind}`} href={href} title={title}
      aria-label={[tr("Deployment #{id}", { id: item.id }), status(item), title].filter(Boolean).join(" · ")}
      onClick={e => {
        if (!follow(e)) return;
        remember({ versionReturn: { trigger: id, y: window.scrollY } });
        navigate(href, { versionFrom: from });
      }}>
      {children}
    </a>
  );
}

export function DeploymentViews(props: Props) {
  const { project, deployments, section, deployment } = props;
  const current = deployments.find(d => d.status === "running");
  const detail = section === "deployments" && !!deployment;
  useLayoutEffect(() => {
    if (detail) {
      document.getElementById("dv-title")?.focus({ preventScroll: true });
      window.scrollTo(0, 0);
      return;
    }
    const back = history.state?.versionReturn;
    if (!back || !deployments.length) return;
    const frame = requestAnimationFrame(() => {
      document.getElementById(back.trigger)?.focus({ preventScroll: true });
      window.scrollTo(0, back.y);
    });
    return () => cancelAnimationFrame(frame);
  }, [section, deployment, project.id, !!deployments.length]);

  return (
    <div className="dv">
      {detail ? <VersionDetail {...props} /> :
        section === "logs" ? <LogPage key={project.id + ":" + deployment} {...props} current={current} /> :
        <>
          {section === "overview" && <ActivityChart key={project.id} name={project.name} deployments={deployments} />}
          <HistoryList {...props} current={current} />
        </>}
    </div>
  );
}

const periods = [
  { label: "Last hour", interval: "Every minute", count: 60, minutes: 1 },
  { label: "Last 24 hours", interval: "Every 15 min", count: 96, minutes: 15 },
  { label: "Last 7 days", interval: "Every 2 hours", count: 84, minutes: 120 },
] as const;

const metrics = [
  { label: "Deploy count", hint: "All deployments started in this period" },
  { label: "Avg. duration", hint: "Average time from start to finish for completed deployments" },
  { label: "Success rate", hint: "Successful deployments divided by completed deployments" },
] as const;

function duration(item: Deployment) {
  if (!item.finishedAt) return null;
  const seconds = (Date.parse(item.finishedAt) - Date.parse(item.createdAt)) / 1000;
  return seconds >= 0 ? seconds : null;
}

function formatDuration(seconds: number) {
  if (seconds < 1) return tr("<1s");
  const rounded = Math.round(seconds);
  return rounded < 60 ? tr("{seconds}s", { seconds: rounded }) :
    tr("{minutes}m {seconds}s", { minutes: Math.floor(rounded / 60), seconds: rounded % 60 });
}

function emptyBucket() {
  return { count: 0, completed: 0, successes: 0, seconds: 0, measured: 0 };
}

function add(bucket: ReturnType<typeof emptyBucket>, item: Deployment) {
  bucket.count++;
  if (item.status !== "running" && item.status !== "failed") return;
  bucket.completed++;
  if (item.status === "running") bucket.successes++;
  const elapsed = duration(item);
  if (elapsed !== null) {
    bucket.seconds += elapsed;
    bucket.measured++;
  }
}

function value(bucket: ReturnType<typeof emptyBucket>, metric: number) {
  if (metric === 0) return bucket.count;
  if (metric === 1) return bucket.measured ? bucket.seconds / bucket.measured : null;
  return bucket.completed ? bucket.successes / bucket.completed * 100 : null;
}

function formatValue(n: number | null, metric: number) {
  if (n === null) return "—";
  if (metric === 1) return formatDuration(n);
  if (metric === 2) return n.toLocaleString(locale(), { maximumFractionDigits: 1 }) + "%";
  return n.toLocaleString(locale());
}

function ActivityChart({ name, deployments }: { name: string; deployments: Deployment[] }) {
  const [period, setPeriod] = useState<number>(history.state?.dvPeriod ?? 1);
  const [metric, setMetric] = useState<number>(history.state?.dvMetric ?? 0);
  const { minutes, count, interval } = periods[period];
  const step = minutes * 60000;
  const end = Date.now();
  const start = end - step * count;
  const total = emptyBucket();
  const buckets = Array.from({ length: count }, emptyBucket);
  let latest: Deployment | undefined;
  for (const item of deployments) {
    const time = Date.parse(item.createdAt);
    if (!(time >= start && time <= end)) continue;
    add(total, item);
    add(buckets[Math.min(count - 1, Math.floor((time - start) / step))], item);
    latest ??= item;
  }

  return (
    <section className="dv-activity" aria-label={tr("Deployment activity")}>
      <div className="dv-insights">
        <span className="dv-interval"><b>{tr("Activity")}</b>{tr(interval)}</span>
        <div className="dv-metrics">
          {metrics.map(({ label, hint }, i) => (
            <button key={label} aria-pressed={i === metric} title={tr(hint)}
              onClick={() => { setMetric(i); remember({ dvMetric: i }); }}>
              <span>{tr(label)}</span>
              <strong>{formatValue(value(total, i), i)}</strong>
            </button>
          ))}
        </div>
        <label className="dv-period"><Clock size={14} />
          <select aria-label={tr("Time range")} value={period} onChange={e => {
            setPeriod(Number(e.target.value));
            remember({ dvPeriod: Number(e.target.value) });
          }}>
            {periods.map((p, i) => <option key={p.label} value={i}>{tr(p.label)}</option>)}
          </select>
          <ChevronDown size={14} />
        </label>
      </div>
      {latest && value(total, metric) !== null ?
        <Trend key={period + "-" + metric} name={name} metric={metric} period={period} start={start} latest={latest}
          values={buckets.map(bucket => value(bucket, metric))} /> :
        <div className="dv-no-data"><Activity size={24} />
          {latest ? tr("No completed deployments in this period.") :
            deployments.length ? tr("No deployments in this period.") : tr("No deployments yet")}
        </div>}
    </section>
  );
}

function Trend({ name, metric, period, start, latest, values }: {
  name: string; metric: number; period: number; start: number; latest: Deployment; values: (number | null)[];
}) {
  const wash = useId();
  const [cursor, setCursor] = useState<number | null>(null);
  const { minutes, count, label } = periods[period];
  const span = minutes * 60000;
  const max = Math.max(1, ...values.map(v => v ?? 0));
  const divisions = metric === 0 ? Math.min(4, Math.max(2, max)) : 4;
  const top = metric === 2 ? 100 : Math.ceil(max / divisions) * divisions;
  const x = (i: number) => (i + .5) / count * 100;
  const y = (v: number) => (1 - v / top) * 100;
  const marker = (Date.parse(latest.createdAt) - start) / (count * span) * 100;
  const date = (index: number, tooltip = false) => {
    const t = new Date(start + index * span);
    const day = (t.getMonth() + 1) + "/" + t.getDate();
    const time = t.toTimeString().slice(0, 5);
    return period === 2 ? day + (tooltip ? " " + time : "") : time;
  };
  const at = cursor ?? count - 1;
  const point = values[at];
  const hint = date(at, true) + " · " + (point === null ? tr("No data") : formatValue(point, metric));
  const position = (e: PointerEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    setCursor(Math.max(0, Math.min(count - 1, Math.floor((e.clientX - rect.left) / rect.width * count))));
  };
  // Sparse buckets are easier to compare as bars. Never connect missing measurements.
  const sparse = values.filter(v => v !== null && (metric !== 0 || v > 0)).length < count / 4;
  const path = sparse ? "" : values.map((v, i) => {
    if (v === null) return "";
    const previous = values[i - 1];
    if (previous == null) return `M${x(i)} ${y(v)}`;
    const middle = i / count * 100;
    return `C${middle} ${y(previous)} ${middle} ${y(v)} ${x(i)} ${y(v)}`;
  }).join(" ");
  const axis = (n: number) => metric === 1 && n ? formatDuration(n) : n + (metric === 2 ? "%" : "");

  return (
    <div className="dv-plot" data-metric={metric}>
      <div className="dv-graph">
        <div className="dv-slider" role="slider" tabIndex={0} aria-label={tr(label) + " · " + tr(metrics[metric].label)}
          aria-valuemin={0} aria-valuemax={count - 1} aria-valuenow={at} aria-valuetext={hint}
          onPointerDown={position} onPointerMove={position} onPointerLeave={e => { if (e.pointerType === "mouse") setCursor(null); }}
          onFocus={() => setCursor(old => old ?? count - 1)} onBlur={() => setCursor(null)}
          onKeyDown={e => {
            if (e.key === "Escape") { setCursor(null); return; }
            if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) return;
            e.preventDefault();
            setCursor(e.key === "Home" ? 0 : e.key === "End" ? count - 1 :
              Math.max(0, Math.min(count - 1, at + (e.key === "ArrowRight" ? 1 : -1))));
          }}>
          {Array.from({ length: divisions + 1 }, (_, i) =>
            <div key={i} className="dv-guide" style={{ top: (i / divisions * 100) + "%" }}>
              <span>{axis(top - top / divisions * i)}</span>
            </div>)}
          <svg viewBox="0 0 100 100" aria-hidden="true" preserveAspectRatio="none">
            <defs><linearGradient id={wash} x1="0" y1="0" x2="0" y2="1">
              <stop stopColor="currentColor" stopOpacity={sparse ? .95 : .2} />
              <stop offset="1" stopColor="currentColor" stopOpacity={sparse ? .27 : .01} />
            </linearGradient></defs>
            {sparse ? values.map((v, i) => v !== null && v > 0 &&
              <rect key={i} x={x(i) - 38 / count} width={76 / count} y={y(v)} height={100 - y(v)} rx={12 / count} ry="1" fill={`url(#${wash})`} />) :
              <>
                {metric === 0 && <path d={`${path} V100 H${x(0)} Z`} fill={`url(#${wash})`} />}
                <path d={path} fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
              </>}
          </svg>
          {values.map((v, i) => metric !== 0 && v !== null && (v === 0 || !sparse && values[i - 1] == null && values[i + 1] == null) &&
            <i className="dv-point" key={i} style={{ top: y(v) + "%", left: x(i) + "%" }} />)}
          {Array.from({ length: 9 }, (_, i) =>
            <span key={i} className="dv-tick" style={{ left: (i * 12.5) + "%" }}>{i === 8 ? tr("Now") : date(i * count / 8)}</span>)}
          {cursor !== null && (
            <div className="dv-cursor" style={{ left: x(at) + "%" }}>
              <span className={at >= count / 2 ? "dv-right" : ""}>{hint}</span>
              {point !== null && <i className="dv-point" style={{ top: y(point) + "%" }} />}
            </div>
          )}
        </div>
        <div className="dv-event" style={{ "--marker": marker + "%" } as CSSProperties}>
          <VersionLink name={name} item={latest} kind="marker" from="overview">
            <Rocket size={12} />{tr("Deployment #{id}", { id: latest.id })}
          </VersionLink>
        </div>
      </div>
    </div>
  );
}

function status(item: Deployment) {
  if (item.status === "running") return tr("Succeeded");
  return item.status === "empty" ? tr("No deployments") : tr(item.status);
}

function StateIcon({ item }: { item: Deployment }) {
  const Icon = item.status === "running" ? Check : item.status === "failed" ? X : LoaderCircle;
  return <span className={`dv-state dv-${item.status}`} title={status(item)}><Icon size={13} strokeWidth={2.6} /></span>;
}

function HistoryList({ project, deployments, section, current }: Props & { current?: Deployment }) {
  const overview = section === "overview";
  const list = overview ? deployments.slice(0, 3) : deployments;
  return (
    <section className="dv-recent">
      <div className="spread">
        <h2>{overview ? tr("Recent deployments") : tr("Deployments")}</h2>
        {overview ?
          <a className="dv-more" href={projectPath(project.name, "deployments")} onClick={e => {
            if (follow(e)) navigate(e.currentTarget.pathname);
          }}>{tr("View all")}<ChevronRight size={14} /></a> :
          <span>{list.length === 1 ? tr("1 deployment") : tr("{count} deployments", { count: list.length })}</span>}
      </div>
      {!list.length && <p className="dv-empty">{tr("No deployments yet. Select Deploy to upload a ZIP.")}</p>}
      {list.map(item => {
        const summary = item.error || repoIdentity(item)?.name || (item.source === "git" ? tr("Git repository") : tr("Uploaded source"));
        const elapsed = duration(item);
        return (
          <VersionLink key={item.id} item={item} name={project.name} from={section} kind="record" title={summary}>
            <StateIcon item={item} />
            <span className="dv-id">#{item.id}</span>
            <span className="dv-summary cut">{summary}</span>
            {current?.id === item.id && <span className="dv-live">{tr(deployments[0] === item ? "Current" : "Last successful")}</span>}
            <span className="dv-ref cut">{item.framework}</span>
            <span className="dv-duration">{elapsed === null ? status(item) : formatDuration(elapsed)}</span>
            <time dateTime={item.createdAt} title={new Date(item.createdAt).toLocaleString(locale())}>{relativeTime(item.createdAt)}</time>
            <ChevronRight size={15} />
          </VersionLink>
        );
      })}
    </section>
  );
}

function VersionDetail({ project, deployment, deployments, onRollback, reload }: Props) {
  const item = deployments.find(d => String(d.id) === deployment);
  const latest = deployments[0];
  const from: Origin = history.state?.versionFrom ?? "deployments";
  const back = from === "overview" ? tr("Back to overview") : from === "logs" ? tr("Back to logs") : tr("Back to deployments");
  const elapsed = item && duration(item);
  const rollback = item?.status === "running" && item.image && item.image !== latest?.image &&
    (latest?.status === "running" || latest?.status === "failed");
  return (
    <section className="dv-detail" aria-labelledby="dv-title">
      <a href={projectPath(project.name, from)} className="dv-back" onClick={e => {
        if (!follow(e)) return;
        if (history.state?.versionFrom && history.length > 1) history.back();
        else navigate(e.currentTarget.pathname);
      }}><ArrowLeft size={15} />{back}</a>
      {!item ? <h2 id="dv-title" tabIndex={-1}>{tr("Deployment not found")}</h2> : <>
        <div className="dv-heading spread">
          <div className="dv-line flex">
            <h2 id="dv-title" tabIndex={-1}>{tr("Deployment #{id}", { id: item.id })}</h2>
            <span className="dv-status"><StateIcon item={item} />{status(item)}</span>
            {latest === item && item.status === "running" && <span className="dv-live">{tr("Current")}</span>}
            <time dateTime={item.createdAt}>{new Date(item.createdAt).toLocaleString(locale())}</time>
            {elapsed != null && <span>{tr("Took {duration}", { duration: formatDuration(elapsed) })}</span>}
          </div>
          {rollback && <button className="btn btn-sm" onClick={() => onRollback(item.id)}>
            <RotateCcw size={14} />{tr("Roll back to this version")}
          </button>}
        </div>
        <div className="dv-source">
          {repoIdentity(item) ? <RepoLink project={item} mode="badge" /> :
            item.source === "git" ? <span>{tr("Git repository")}</span> : <span><Upload size={15} />{tr("Uploaded source")}</span>}
          {item.framework && <span>{tr("Framework: {framework}", { framework: item.framework })}</span>}
          {item.image && <code>{item.image}</code>}
        </div>
        {item.error && <p className="dv-error">{item.error}</p>}
        <h3><Terminal size={17} />{tr("Build log")}</h3>
        <BuildLog key={item.id} item={item} reload={reload} />
      </>}
    </section>
  );
}

function LogPage({ project, deployments, deployment, current, reload }: Props & { current?: Deployment }) {
  const [build, setBuild] = useState<boolean>(history.state?.dvBuild ?? !!deployment);
  const [selected, setSelected] = useState<string>(history.state?.dvBuildId ?? deployment ?? "");
  const item = build ? selected ? deployments.find(d => String(d.id) === selected) : deployments[0] : current;
  return (
    <section>
      <div className="dv-log-head spread">
        <div className="flex">
          {[false, true].map(mode => (
            <button key={String(mode)} className={`btn btn-sm ${mode === build ? "btn-primary" : ""}`} aria-pressed={mode === build}
              onClick={() => { setBuild(mode); remember({ dvBuild: mode }); }}>
              {mode ? tr("Build log") : tr("Runtime log")}
            </button>
          ))}
        </div>
        {item && <VersionLink name={project.name} from="logs" item={item} kind="version">#{item.id}<ChevronRight size={14} /></VersionLink>}
      </div>
      {build ? <>
        {deployments.length > 0 && (
          <div className="dv-log-meta">
            <select aria-label={tr("Deployment")} value={item?.id ?? ""} onChange={e => {
              setSelected(e.target.value); remember({ dvBuildId: e.target.value });
            }}>
              {!item && <option disabled value="">{tr("Deployment not found")}</option>}
              {deployments.map(d => <option key={d.id} value={d.id}>#{d.id} · {status(d)} · {relativeTime(d.createdAt)}</option>)}
            </select>
          </div>
        )}
        {item ? <BuildLog key={item.id} item={item} reload={reload} /> :
          <p className="dv-empty">{deployments.length ? tr("Deployment not found") : tr("No deployments yet")}</p>}
      </> : <RuntimeLog name={project.name} />}
    </section>
  );
}

function LogOutput({ output, placeholder }: { output: string; placeholder: string }) {
  const ref = useRef<HTMLPreElement>(null);
  const followTail = useRef(true);
  useLayoutEffect(() => {
    const el = ref.current;
    if (el && followTail.current) el.scrollTop = el.scrollHeight;
  }, [output]);
  return (
    <pre className="dv-output" tabIndex={0} ref={ref} onScroll={e => {
      const el = e.currentTarget;
      followTail.current = el.scrollHeight - el.scrollTop - el.clientHeight < 20;
    }}>{output || <span>{placeholder}</span>}</pre>
  );
}

function LogError({ message, retry }: { message: string; retry: () => void }) {
  return <div role="alert" className="dv-error">
    {errorText(message)} <button className="btn btn-sm" onClick={retry}>{tr("Retry")}</button>
  </div>;
}

function BuildLog({ item, reload }: { item: Deployment; reload: () => void }) {
  const [text, setText] = useState("");
  const [done, setDone] = useState(false);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  const refresh = useRef(reload);
  refresh.current = reload;

  useEffect(() => {
    const controller = new AbortController();
    setDone(false);
    setError("");
    setText("");
    let buffer = "";
    let timer: number | undefined;
    // Batch bursts during a long replay to keep the log readable as it arrives.
    const flush = () => {
      clearTimeout(timer);
      timer = undefined;
      if (!controller.signal.aborted) setText(buffer);
    };
    streamLogs(item.logsUrl, line => {
      buffer += line + "\n";
      timer ??= window.setTimeout(flush, 80);
    }, controller.signal).then(() => {
      if (!controller.signal.aborted) {
        flush();
        setDone(true);
        refresh.current();
      }
    }).catch(err => {
      if (!controller.signal.aborted) {
        flush();
        setError(err.message);
      }
    });
    return () => { controller.abort(); clearTimeout(timer); };
  }, [item.logsUrl, attempt]);

  return <>
    {error && <LogError message={error} retry={() => setAttempt(n => n + 1)} />}
    {(!error || text) && <LogOutput output={text} placeholder={done ? tr("Build logs are no longer available.") : tr("Waiting for log output…")} />}
  </>;
}

function RuntimeLog({ name }: { name: string }) {
  const [snapshot, setSnapshot] = useState<RuntimeSnapshot>();
  const [pod, setPod] = useState<string>(history.state?.dvPod ?? "");
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let cancelled = false;
    let timer: number;
    const load = async () => {
      try {
        if (document.hidden) return;
        const data = await runtimeLogs(name, pod);
        if (!cancelled) { setSnapshot(data); setError(""); }
      } catch (e) {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      } finally {
        if (!cancelled) timer = window.setTimeout(load, 5000);
      }
    };
    load();
    return () => { cancelled = true; clearTimeout(timer); };
  }, [name, pod, attempt]);

  return <>
    <div className="dv-log-meta">
      {snapshot && snapshot.pods.length > 1 ?
        <select aria-label={tr("Instance")} value={snapshot.pod} onChange={e => {
          setPod(e.target.value); remember({ dvPod: e.target.value });
        }}>{snapshot.pods.map(id => <option key={id} value={id}>{id}</option>)}</select> :
        snapshot?.pod && <span className="cut">{snapshot.pod}</span>}
      <span>{tr("Last 200 lines · Updates every 5s")}</span>
    </div>
    {error ? <LogError message={error} retry={() => setAttempt(n => n + 1)} /> :
      <LogOutput key={snapshot?.pod} output={snapshot?.text ?? ""}
        placeholder={!snapshot ? tr("Waiting for log output…") : snapshot.pod ? tr("No runtime logs yet.") : tr("No running instances.")} />}
  </>;
}
