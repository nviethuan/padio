'use client';

import { useState } from 'react';
import type { FormEvent } from 'react';

interface Props {
  onLogin: (username: string, password: string) => Promise<string | null>;
  onClose: () => void;
}

export default function LoginModal({ onLogin, onClose }: Props) {
  const [usn, setUsn] = useState('');
  const [pass, setPass] = useState('');
  const [error, setError] = useState('');

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    const err = await onLogin(usn.trim(), pass);
    if (err) setError(err);
  };

  return (
    <div id="login">
      <form onSubmit={(e) => void submit(e)}>
        <h2>Đăng nhập</h2>
        <input
          placeholder="USN"
          autoComplete="username"
          autoCapitalize="off"
          autoFocus
          value={usn}
          onChange={(e) => setUsn(e.target.value)}
        />
        <input
          type="password"
          placeholder="PASS"
          autoComplete="current-password"
          value={pass}
          onChange={(e) => setPass(e.target.value)}
        />
        <div className="err">{error}</div>
        <div className="lrow">
          <button type="submit">Đăng nhập</button>
          <button type="button" className="cancel" onClick={onClose}>
            Huỷ
          </button>
        </div>
      </form>
    </div>
  );
}
