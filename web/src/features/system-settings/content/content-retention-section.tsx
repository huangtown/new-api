import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { StaticRowActions } from '@/components/data-table/static/static-row-actions'
import { ErrorState } from '@/components/error-state'
import { JsonCodeEditor } from '@/components/json-code-editor'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'

type RetentionRule = { user_id: number; groups: string[] }
type RetentionConfig = {
  enabled: boolean
  rules: RetentionRule[]
  max_response_mb: number
  retention_days: number
}
type RetentionResponse = { success: boolean; data: RetentionConfig }
type RetentionDraft = Omit<RetentionConfig, 'rules'> & { json: string }
const queryKey = ['content-retention-config']
const configPath = '/api/option/content_retention'

const rulesSchema = z
  .array(
    z.object({
      user_id: z.number().int().positive().max(Number.MAX_SAFE_INTEGER),
      groups: z
        .array(z.string().trim().min(1).max(128))
        .min(1)
        .max(100)
        .refine((value) => value.length === new Set(value).size),
    })
  )
  .max(1000)

function parseRules(value: string): RetentionRule[] | null {
  try {
    const parsed: unknown = JSON.parse(value)
    const result = rulesSchema.safeParse(parsed)
    return result.success ? result.data : null
  } catch {
    return null
  }
}

function formatRules(rules: RetentionRule[]) {
  return JSON.stringify(rules, null, 2)
}

type Props = {
  config: RetentionConfig
}

export function ContentRetentionSection() {
  const { t } = useTranslation()
  const config = useQuery({
    queryKey,
    queryFn: async ({ signal }) =>
      requireServerSuccess(
        (await api.get<RetentionResponse>(configPath, { signal })).data
      ).data,
    meta: { errorToast: false },
  })
  let content = <LoadingState />
  if (config.data) {
    content = <ContentRetentionEditor config={config.data} />
  } else if (!config.isPending) {
    content = (
      <ErrorState
        title={t('Failed to load settings')}
        onRetry={() => void config.refetch()}
      />
    )
  }
  return (
    <SettingsSection title={t('API Content Retention')}>
      {content}
    </SettingsSection>
  )
}

function ContentRetentionEditor(props: Props) {
  const { t } = useTranslation()
  const inputId = useId()
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState<RetentionDraft | null>(null)
  const current = draft ?? {
    ...props.config,
    json: formatRules(props.config.rules),
  }
  const rules = useMemo(() => parseRules(current.json), [current.json])
  const [tab, setTab] = useState('visual')
  const [editingIndex, setEditingIndex] = useState<number | null>(null)
  const [userID, setUserID] = useState('')
  const [groups, setGroups] = useState('')

  const saveConfig = useMutation({
    mutationFn: async (value: RetentionConfig) => {
      await queryClient.cancelQueries({ queryKey })
      return requireServerSuccess(
        (await api.put<RetentionResponse>(configPath, value)).data
      ).data
    },
    onSuccess: (value) => {
      queryClient.setQueryData(queryKey, value)
      setDraft(null)
      toast.success(t('Content retention settings saved'))
    },
    onError: (error) =>
      handleServerError(error, t('Failed to save content retention settings')),
  })

  const editDraft = (values: Partial<RetentionDraft>) => {
    setDraft((previous) => ({ ...(previous ?? current), ...values }))
  }

  const clearRow = () => {
    setEditingIndex(null)
    setUserID('')
    setGroups('')
  }

  const editRule = (index: number) => {
    const rule = rules?.[index]
    if (!rule) return
    editDraft({})
    setEditingIndex(index)
    setUserID(String(rule.user_id))
    setGroups(rule.groups.join(', '))
  }

  const saveRule = () => {
    if (!rules) return
    const parsedUserID = Number(userID.trim())
    const parsedGroups = groups
      .split(',')
      .map((value) => value.trim())
      .filter(Boolean)
    const result = rulesSchema.safeParse([
      { user_id: parsedUserID, groups: parsedGroups },
    ])
    if (!result.success) {
      toast.error(t('Enter a valid user ID and at least one group'))
      return
    }
    const next = [...rules]
    if (editingIndex === null) next.push(result.data[0])
    else next[editingIndex] = result.data[0]
    if (!rulesSchema.safeParse(next).success) {
      toast.error(t('Enter valid retention rules JSON'))
      return
    }
    editDraft({ json: formatRules(next) })
    clearRow()
  }

  const removeRule = (index: number) => {
    if (!rules) return
    editDraft({
      json: formatRules(rules.filter((_, itemIndex) => itemIndex !== index)),
    })
    if (editingIndex === index) clearRow()
    else if (editingIndex !== null && index < editingIndex) {
      setEditingIndex(editingIndex - 1)
    }
  }

  const rowPending = editingIndex !== null || userID !== '' || groups !== ''
  const validLimits =
    Number.isInteger(current.max_response_mb) &&
    current.max_response_mb >= 1 &&
    current.max_response_mb <= 512 &&
    Number.isInteger(current.retention_days) &&
    current.retention_days >= 1 &&
    current.retention_days <= 3650

  const save = () => {
    if (
      !rules ||
      rowPending ||
      !validLimits ||
      (current.enabled && rules.length === 0)
    ) {
      return
    }
    saveConfig.mutate({
      enabled: current.enabled,
      max_response_mb: current.max_response_mb,
      retention_days: current.retention_days,
      rules,
    })
  }

  return (
    <fieldset className='min-w-0 space-y-6' disabled={saveConfig.isPending}>
      <div className='flex items-center justify-between rounded-lg border p-3'>
        <div>
          <Label htmlFor={`${inputId}-enabled`}>
            {t('Enable API content retention')}
          </Label>
          <p className='text-muted-foreground text-xs'>
            {t('Only matching API token requests are retained on the server')}
          </p>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Archives contain original request and response content, including any sensitive data sent in the body'
            )}
          </p>
        </div>
        <Switch
          id={`${inputId}-enabled`}
          checked={current.enabled}
          onCheckedChange={(enabled) => editDraft({ enabled })}
        />
      </div>
      <div className='grid gap-4 sm:grid-cols-2'>
        <div className='space-y-2'>
          <Label htmlFor={`${inputId}-max`}>
            {t('Maximum response size (MB)')}
          </Label>
          <Input
            id={`${inputId}-max`}
            type='number'
            min={1}
            max={512}
            value={current.max_response_mb || ''}
            onChange={(event) =>
              editDraft({ max_response_mb: Number(event.target.value) })
            }
          />
        </div>
        <div className='space-y-2'>
          <Label htmlFor={`${inputId}-days`}>
            {t('Retention period (days)')}
          </Label>
          <Input
            id={`${inputId}-days`}
            type='number'
            min={1}
            max={3650}
            value={current.retention_days || ''}
            onChange={(event) =>
              editDraft({ retention_days: Number(event.target.value) })
            }
          />
        </div>
      </div>
      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value='visual' disabled={!rules}>
            {t('Visual editor')}
          </TabsTrigger>
          <TabsTrigger value='json' disabled={rowPending}>
            {t('JSON editor')}
          </TabsTrigger>
        </TabsList>
        <TabsContent value='visual' className='space-y-4'>
          <div className='grid gap-3 sm:grid-cols-[180px_1fr_auto_auto]'>
            <Input
              aria-label={t('User ID')}
              placeholder={t('User ID')}
              value={userID}
              onChange={(event) => setUserID(event.target.value)}
            />
            <Input
              aria-label={t('Groups')}
              placeholder={t('Groups, comma separated, or *')}
              value={groups}
              onChange={(event) => setGroups(event.target.value)}
            />
            <Button type='button' onClick={saveRule}>
              <Plus className='mr-2 h-4 w-4' />
              {editingIndex === null ? t('Add rule') : t('Update rule')}
            </Button>
            {rowPending && (
              <Button type='button' variant='outline' onClick={clearRow}>
                {t('Cancel')}
              </Button>
            )}
          </div>
          <StaticDataTable
            data={rules ?? []}
            getRowKey={(_, index) => index}
            emptyContent={t('No retention rules configured')}
            columns={[
              {
                id: 'user',
                header: t('User ID'),
                cell: (rule) => rule.user_id,
              },
              {
                id: 'groups',
                header: t('Groups'),
                cell: (rule) => rule.groups.join(', '),
              },
              {
                id: 'actions',
                header: t('Actions'),
                cell: (_, index) => (
                  <StaticRowActions
                    editLabel={t('Edit')}
                    deleteLabel={t('Delete')}
                    menuLabel={t('Open menu')}
                    onEdit={() => editRule(index)}
                    onDelete={() => removeRule(index)}
                  />
                ),
              },
            ]}
          />
        </TabsContent>
        <TabsContent value='json'>
          <JsonCodeEditor
            value={current.json}
            onChange={(json) => editDraft({ json })}
            disabled={saveConfig.isPending}
            heightClassName='h-80 min-h-80'
            ariaLabel={t('Content retention rules JSON')}
            aria-invalid={!rules}
          />
          {!rules && (
            <p className='text-destructive text-sm'>
              {t('Enter valid retention rules JSON')}
            </p>
          )}
        </TabsContent>
      </Tabs>
      {current.enabled && rules?.length === 0 && (
        <p className='text-destructive text-sm'>
          {t('No retention rules configured')}
        </p>
      )}
      <SettingsPageFormActions
        onSave={save}
        onReset={() => {
          setDraft(null)
          clearRow()
        }}
        isSaving={saveConfig.isPending}
        isResetDisabled={!draft && !rowPending}
        isSaveDisabled={
          !draft ||
          !rules ||
          rowPending ||
          !validLimits ||
          (current.enabled && rules.length === 0)
        }
      />
    </fieldset>
  )
}
