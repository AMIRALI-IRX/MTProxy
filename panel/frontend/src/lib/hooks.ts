import { useCallback, useEffect, useRef, useState } from 'react';
import { errMsg } from './api';

/**
 * Async data hook with race protection: only the latest request may
 * write state, so a slow earlier response can never overwrite a newer
 * one (e.g. switching nodes quickly). When deps change or a refresh
 * fails, previous data is marked stale instead of posing as current.
 */
export function useAsync<T>(fn: () => Promise<T>, deps: unknown[] = []) {
  const [data, setData] = useState<T | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [stale, setStale] = useState(false);
  const fnRef = useRef(fn);
  useEffect(() => { fnRef.current = fn; });
  const seq = useRef(0);
  const depsKey = JSON.stringify(deps);
  const prevDepsKey = useRef(depsKey);
  const alive = useRef(true);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);

  const reload = useCallback(async (quiet = false) => {
    const mySeq = ++seq.current;
    if (!quiet) setLoading(true);
    try {
      const d = await fnRef.current();
      if (alive.current && seq.current === mySeq) {
        setData(d); setError(null); setStale(false);
      }
      return d;
    } catch (e) {
      if (alive.current && seq.current === mySeq) {
        setError(errMsg(e));
        setStale(true);
      }
      return null;
    } finally {
      if (alive.current && seq.current === mySeq) setLoading(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);

  useEffect(() => {
    // A different entity (node id, language, ...) must not keep showing the
    // previous entity's data while the new request is in flight.
    if (prevDepsKey.current !== depsKey) {
      prevDepsKey.current = depsKey;
      setData(null); setError(null);
    }
    setStale(true); void reload();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [reload]);
  return { data, setData, loading, error, stale, reload };
}
