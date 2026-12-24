import React, { useState } from 'react';
import { Eye, EyeOff, Languages, Lock, Moon, Sun, User as UserIcon } from 'lucide-react';
import { api, errMsg, setCsrf } from '../lib/api';
import { usePrefs } from '../lib/i18n';
import type { User } from '../lib/types';
import { BrandLogo, Button, Field, IconButton, Input, useToast } from '../components/ui';
import { BrandLinks } from '../components/BrandLinks';

export default function Login({ onLogin }: { onLogin: (user: User) => void }) {
  const { t, lang, setLang, theme, setTheme } = usePrefs();
  const toast = useToast();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [showPw, setShowPw] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!username.trim() || !password) { setError(t('required')); return; }
    setBusy(true); setError(null);
    try {
      const res = await api.post<{ user: User; csrf_token: string }>('/auth/login', { username: username.trim(), password });
      setCsrf(res.csrf_token);
      toast('success', `${t('welcomeBack')}: ${res.user.username}`);
      onLogin(res.user);
    } catch (err) {
      setError(errMsg(err) || t('loginFailed'));
    } finally { setBusy(false); }
  };

  return (
    <div className="min-h-dvh flex flex-col">
      <div className="flex justify-end gap-1 p-4">
        <IconButton label={t('language')} onClick={() => setLang(lang === 'fa' ? 'en' : 'fa')}>
          <span className="flex items-center gap-1 text-xs font-bold"><Languages className="w-5 h-5" />{lang === 'fa' ? 'EN' : 'فا'}</span>
        </IconButton>
        <IconButton label={theme === 'dark' ? t('lightMode') : t('darkMode')} onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>
          {theme === 'dark' ? <Sun className="w-5 h-5" /> : <Moon className="w-5 h-5" />}
        </IconButton>
      </div>
      <main className="flex-1 flex items-center justify-center px-4 pb-16">
        <div className="w-full max-w-md">
          <div className="text-center mb-7">
            <BrandLogo className="inline-block w-[72px] h-[72px] mb-4 drop-shadow-[0_14px_34px_rgba(37,99,255,.5)] animate-fadeUp" />
            <h1 className="text-2xl font-extrabold text-slate-900 dark:text-white">{t('appName')}</h1>
            <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">{t('tagline')}</p>
          </div>
          <form onSubmit={submit} className="glass-surface border border-slate-200/70 dark:border-slate-800/90 rounded-3xl shadow-card dark:shadow-card-dark p-6 sm:p-8 space-y-5 animate-fadeUp">
            <div>
              <h2 className="font-bold text-slate-900 dark:text-white">{t('loginTitle')}</h2>
              <p className="text-[13px] text-slate-500 dark:text-slate-400 mt-0.5">{t('loginSub')}</p>
            </div>
            {error && (
              <div role="alert" className="rounded-xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-sm px-4 py-3 break-words">{error}</div>
            )}
            <Field label={t('username')} controlId="login-username">
              <div className="relative">
                <UserIcon className="w-[18px] h-[18px] absolute start-3.5 top-1/2 -translate-y-1/2 text-slate-500 dark:text-slate-400" />
                <Input id="login-username" value={username} autoFocus
                  onChange={(e) => { setUsername(e.target.value); setError(null); }} autoComplete="username"
                  dir="ltr" className="ps-10 text-start" placeholder="admin" />
              </div>
            </Field>
            <Field label={t('password')} controlId="login-password">
              <div className="relative">
                <Lock className="w-[18px] h-[18px] absolute start-3.5 top-1/2 -translate-y-1/2 text-slate-500 dark:text-slate-400" />
                <Input id="login-password" value={password}
                  onChange={(e) => { setPassword(e.target.value); setError(null); }} autoComplete="current-password"
                  type={showPw ? 'text' : 'password'} dir="ltr" className="ps-10 pe-11 text-start" placeholder="••••••••" />
                <button type="button" aria-label={showPw ? t('hidePassword') : t('showPassword')} aria-pressed={showPw} onClick={() => setShowPw(!showPw)}
                  className="absolute end-2 top-1/2 -translate-y-1/2 p-1.5 text-slate-500 dark:text-slate-400 hover:text-slate-600 dark:hover:text-slate-200">
                  {showPw ? <EyeOff className="w-[18px] h-[18px]" /> : <Eye className="w-[18px] h-[18px]" />}
                </button>
              </div>
            </Field>
            <Button type="submit" loading={busy} className="w-full !py-3 text-[15px]">
              {busy ? t('signingIn') : t('login')}
            </Button>
          </form>
          <BrandLinks withLabels className="justify-center mt-5" />
        </div>
      </main>
    </div>
  );
}
