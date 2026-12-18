import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Eye, EyeOff, Lock } from 'lucide-react'
import { type FormEvent, type ReactNode, useCallback, useEffect, useState } from 'react'
import { AUTH_UNAUTHORIZED_EVENT, type AuthStatusResponse, api } from '../../lib/api'
import { queryKeys } from '../../lib/queryKeys'
import { BTN_PRIMARY_CLASS, BTN_SECONDARY_CLASS, INPUT_CLASS, LABEL_CLASS } from '../ui/formStyles'

export interface AuthGateRenderProps {
  authRequired: boolean
  onLogout: () => Promise<void>
}

interface AuthGateProps {
  children: (props: AuthGateRenderProps) => ReactNode
}

export function AuthGate({ children }: AuthGateProps) {
  const queryClient = useQueryClient()
  const [token, setToken] = useState('')
  const [showToken, setShowToken] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [loginError, setLoginError] = useState<string | null>(null)

  const authQuery = useQuery({
    queryKey: queryKeys.authStatus,
    queryFn: api.getAuthStatus,
    retry: false,
    staleTime: 60_000,
  })

  useEffect(() => {
    const handleUnauthorized = () => {
      queryClient.setQueryData<AuthStatusResponse>(queryKeys.authStatus, {
        auth_required: true,
        authenticated: false,
      })
      queryClient.removeQueries({
        predicate: (q) => q.queryKey[0] !== 'auth',
      })
    }
    window.addEventListener(AUTH_UNAUTHORIZED_EVENT, handleUnauthorized)
    return () => {
      window.removeEventListener(AUTH_UNAUTHORIZED_EVENT, handleUnauthorized)
    }
  }, [queryClient])

  const handleLogout = useCallback(async () => {
    try {
      await api.logout()
    } finally {
      queryClient.setQueryData<AuthStatusResponse>(queryKeys.authStatus, {
        auth_required: true,
        authenticated: false,
      })
      queryClient.removeQueries({
        predicate: (q) => q.queryKey[0] !== 'auth',
      })
      setToken('')
      setLoginError(null)
    }
  }, [queryClient])

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    const trimmed = token.trim()
    if (!trimmed) {
      setLoginError('Please enter your access token.')
      return
    }
    setSubmitting(true)
    setLoginError(null)
    try {
      await api.login(trimmed)
      setToken('')
      queryClient.setQueryData<AuthStatusResponse>(queryKeys.authStatus, {
        auth_required: true,
        authenticated: true,
      })
      await queryClient.invalidateQueries({
        predicate: (q) => q.queryKey[0] !== 'auth',
      })
    } catch (err) {
      setLoginError(err instanceof Error ? err.message : 'Sign-in failed')
    } finally {
      setSubmitting(false)
    }
  }

  if (authQuery.isPending) {
    return (
      <div className="min-h-screen bg-(--e-canvas) text-(--e-muted) flex items-center justify-center text-sm">
        Checking session…
      </div>
    )
  }

  if (authQuery.isError) {
    return (
      <div className="min-h-screen bg-(--e-canvas) text-(--e-ink) flex items-center justify-center p-4">
        <div className="w-full max-w-sm rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-6 space-y-4">
          <div className="space-y-1">
            <h1 className="font-serif-editorial text-xl tracking-tight text-(--e-ink)">
              Unable to reach LazyOption
            </h1>
            <p className="text-sm text-(--e-loss)">
              {authQuery.error instanceof Error
                ? authQuery.error.message
                : 'Failed to check authentication status.'}
            </p>
          </div>
          <button
            type="button"
            onClick={() => void authQuery.refetch()}
            className={BTN_SECONDARY_CLASS}
          >
            Retry
          </button>
        </div>
      </div>
    )
  }

  if (authQuery.data.auth_required && !authQuery.data.authenticated) {
    return (
      <div className="min-h-screen bg-(--e-canvas) text-(--e-ink) flex items-center justify-center p-4">
        <div className="w-full max-w-sm rounded-(--r-sm) border border-(--e-hairline) bg-(--e-surface) p-6 space-y-5">
          <div className="flex items-center gap-2.5">
            <img
              src="/favicon.png"
              alt="LazyOption"
              className="w-6 h-6 rounded-(--r-sm) border border-(--e-hairline) shrink-0"
            />
            <span className="font-serif-editorial text-xl tracking-tight text-(--e-ink) leading-none">
              LazyOption
            </span>
          </div>

          <div className="space-y-1">
            <div className="flex items-center gap-1.5 text-sm font-medium text-(--e-ink)">
              <Lock className="w-4 h-4 text-(--e-muted)" />
              <span>Access token required</span>
            </div>
            <p className="text-xs text-(--e-muted) leading-relaxed">
              Enter the server access token configured via{' '}
              <span className="font-mono-num text-(--e-secondary)">-auth-token</span> or{' '}
              <span className="font-mono-num text-(--e-secondary)">LAZYOPTION_AUTH_TOKEN</span>.
            </p>
          </div>

          <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
            <div>
              <label htmlFor="lazyoption-auth-token" className={LABEL_CLASS}>
                Access Token
              </label>
              <div className="relative mt-1.5">
                <input
                  id="lazyoption-auth-token"
                  type={showToken ? 'text' : 'password'}
                  value={token}
                  onChange={(e) => setToken(e.target.value)}
                  autoComplete="current-password"
                  placeholder="Enter access token"
                  disabled={submitting}
                  className={`${INPUT_CLASS} mt-0 pr-9 font-mono-num`}
                />
                <button
                  type="button"
                  onClick={() => setShowToken((prev) => !prev)}
                  className="absolute right-2.5 top-1/2 -translate-y-1/2 text-(--e-muted) hover:text-(--e-ink) transition-colors"
                  title={showToken ? 'Hide token' : 'Show token'}
                  aria-label={showToken ? 'Hide token' : 'Show token'}
                >
                  {showToken ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
                </button>
              </div>
            </div>

            {loginError && (
              <div
                role="alert"
                className="rounded-(--r-sm) border border-(--e-loss)/35 bg-(--e-loss-fill) px-3 py-2 text-xs text-(--e-loss)"
              >
                {loginError}
              </div>
            )}

            <button type="submit" disabled={submitting} className={`${BTN_PRIMARY_CLASS} w-full`}>
              {submitting ? 'Signing in…' : 'Sign In'}
            </button>
          </form>
        </div>
      </div>
    )
  }

  return <>{children({ authRequired: authQuery.data.auth_required, onLogout: handleLogout })}</>
}
