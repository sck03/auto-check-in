<script setup lang="ts">
import { computed, onScopeDispose, ref, watch } from 'vue'
import { request } from '../api'
import { scheduleLabel, time } from '../format'
import type { Account, EnqueueResult, LoginInfo, Site, Template } from '../types'
import AccountForm from '../components/AccountForm.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import StatusBadge from '../components/StatusBadge.vue'
const props = defineProps<{
  accounts: Account[]
  sites: Site[]
  templates: Template[]
  browserAvailable: boolean
}>()
const emit = defineEmits<{ notify: [string]; login: [LoginInfo] }>()
const search = ref(''),
  filter = ref('all'),
  error = ref(''),
  busy = ref(false),
  loginBusy = ref('')
const selected = ref<string[]>([])
const selectedSet = computed(() => new Set(selected.value))
const page = ref(0)
const pageSize = 50
let disposed = false
onScopeDispose(() => {
  disposed = true
})
const editing = ref<Account | null | undefined>(undefined)
const deleting = ref<Account | null>(null),
  retrying = ref<Account | null>(null)
const siteMap = computed(() => new Map(props.sites.map((s) => [s.id, s])))
const attention = (a: Account) =>
  ['needs_attention', 'unverified', 'interrupted'].includes(a.last_status)
const accountIndex = computed(() => {
  const searchNames = new Map<string, string>()
  const existing = new Set<string>()
  let attentionCount = 0
  for (const account of props.accounts) {
    existing.add(account.id)
    searchNames.set(
      account.id,
      (account.name + ' ' + (siteMap.value.get(account.site_id)?.name || '')).toLowerCase(),
    )
    if (attention(account)) attentionCount++
  }
  return { searchNames, existing, attentionCount }
})
const skipped = ref<string[]>([])
const skippedPage = ref(0)
const searchTerm = computed(() => search.value.toLowerCase())
const filtered = computed(() =>
  props.accounts.filter((a) => {
    const matches = accountIndex.value.searchNames.get(a.id)?.includes(searchTerm.value)
    return (
      matches &&
      (filter.value === 'all' ||
        (filter.value === 'attention' && attention(a)) ||
        (filter.value === 'enabled' && a.enabled))
    )
  }),
)
const hasAuth = (a: Account) => a.auth.has_password || a.auth.has_session || a.auth.has_token
const pageCount = computed(() => Math.max(1, Math.ceil(filtered.value.length / pageSize)))
const visibleAccounts = computed(() =>
  filtered.value.slice(page.value * pageSize, (page.value + 1) * pageSize),
)
watch([search, filter], () => {
  page.value = 0
})
watch(pageCount, (count) => {
  page.value = Math.min(page.value, count - 1)
})
watch(
  () => props.accounts,
  () => {
    selected.value = selected.value.filter((id) => accountIndex.value.existing.has(id))
  },
)
async function run(ids: string[] = [], retry = false) {
  if (busy.value) return
  skipped.value = []
  skippedPage.value = 0
  busy.value = true
  error.value = ''
  try {
    const result = await request<EnqueueResult[]>('/runs', 'POST', { account_ids: ids, retry })
    const accepted = result.filter((r) => r.accepted).length
    if (accepted < result.length) {
      const names = new Map(props.accounts.map((a) => [a.id, a.name]))
      skipped.value = result
        .filter((r) => !r.accepted)
        .map((r) => `${names.get(r.account_id) || r.account_id} · ${r.message}`)
    }
    emit(
      'notify',
      accepted
        ? accepted + ' 个账号已加入队列' + (accepted < result.length ? '，其余账号已跳过' : '')
        : result[0]?.message || '没有可执行的账号',
    )
    retrying.value = null
  } catch (e) {
    error.value = e instanceof Error ? e.message : '执行失败'
  } finally {
    busy.value = false
  }
}
function runOne(a: Account) {
  if (a.execution.retry) retrying.value = a
  else void run([a.id])
}
async function toggle(a: Account) {
  try {
    await request('/accounts/' + a.id, 'PUT', {
      name: a.name,
      site_id: a.site_id,
      enabled: !a.enabled,
      schedule: a.schedule,
      version: a.version,
    })
  } catch (e) {
    error.value = (e as Error).message
  }
}
async function remove() {
  if (!deleting.value) return
  busy.value = true
  try {
    await request('/accounts/' + deleting.value.id, 'DELETE')
    deleting.value = null
    emit('notify', '账号已删除，历史记录已保留')
  } catch (e) {
    error.value = (e as Error).message
    deleting.value = null
  } finally {
    busy.value = false
  }
}
async function login(a: Account) {
  loginBusy.value = a.id
  error.value = ''
  try {
    const info =
      a.active_status === 'waiting_user'
        ? await request<LoginInfo>('/sessions/' + a.active_run_id)
        : await request<LoginInfo>('/accounts/' + a.id + '/login', 'POST')
    if (disposed) {
      await request('/sessions/' + info.id, 'DELETE', undefined, { timeoutMs: 12000 }).catch(
        () => undefined,
      )
      return
    }
    emit('login', info)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    loginBusy.value = ''
  }
}
function accountSaved() {
  editing.value = undefined
  emit('notify', '账号已保存')
}
function checkAll(event: Event) {
  selected.value = (event.target as HTMLInputElement).checked ? filtered.value.map((a) => a.id) : []
}
</script>
<template>
  <div class="section-heading">
    <div>
      <h2>
        我的账号 <span class="count">{{ accounts.length }}</span>
      </h2>
      <p>一次配置，把每天的签到交给计划。</p>
    </div>
    <div class="actions">
      <button class="button secondary" :disabled="busy || !accounts.length" @click="run(selected)">
        <Icon name="play" />{{
          selected.length ? '执行所选 (' + selected.length + ')' : '全部签到'
        }}</button
      ><button class="button primary" :disabled="!sites.length" @click="editing = null">
        <Icon name="plus" />添加账号
      </button>
    </div>
  </div>
  <div v-if="error" class="notice error" role="alert">
    {{ error
    }}<button class="icon-button" aria-label="关闭错误提示" @click="error = ''">
      <Icon name="close" />
    </button>
  </div>
  <details v-if="skipped.length" class="advanced" open>
    <summary>已跳过 {{ skipped.length }} 个账号</summary>
    <p
      v-for="(reason, i) in skipped.slice(skippedPage * pageSize, (skippedPage + 1) * pageSize)"
      :key="i"
      class="field-help"
    >
      {{ reason }}
    </p>
    <div v-if="skipped.length > pageSize" class="actions">
      <button class="small-button" :disabled="!skippedPage" @click="skippedPage--">上一页</button>
      <button
        class="small-button"
        :disabled="(skippedPage + 1) * pageSize >= skipped.length"
        @click="skippedPage++"
      >
        下一页
      </button>
    </div>
  </details>
  <div class="panel">
    <div class="table-toolbar">
      <div class="filter-tabs">
        <button :class="{ active: filter === 'all' }" @click="filter = 'all'">全部账号</button
        ><button :class="{ active: filter === 'enabled' }" @click="filter = 'enabled'">
          已启用</button
        ><button :class="{ active: filter === 'attention' }" @click="filter = 'attention'">
          需要处理
          <span v-if="accountIndex.attentionCount">{{ accountIndex.attentionCount }}</span>
        </button>
      </div>
      <label class="search"
        ><Icon name="search" /><input
          v-model="search"
          aria-label="搜索账号"
          placeholder="搜索账号或站点"
      /></label>
    </div>
    <div v-if="!accounts.length" class="empty-state">
      <div class="empty-icon"><Icon name="grid" :size="32" /></div>
      <h3>从第一个账号开始</h3>
      <p>选择站点、添加账号，再绑定登录会话。<br />每天早晨，程序会按各自的随机时间执行。</p>
      <button class="button primary" :disabled="!sites.length" @click="editing = null">
        <Icon name="plus" />添加第一个账号
      </button>
    </div>
    <div v-else class="table-scroll">
      <table class="account-table">
        <thead>
          <tr>
            <th class="check-cell">
              <input
                type="checkbox"
                aria-label="选择当前列表全部账号"
                :checked="filtered.length > 0 && filtered.every((a) => selectedSet.has(a.id))"
                @change="checkAll"
              />
            </th>
            <th>账号 / 站点<span class="mobile-label"> · 北京时间</span></th>
            <th>签到状态</th>
            <th>下次计划 <span class="muted">北京时间</span></th>
            <th>自动</th>
            <th class="align-right">操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="a in visibleAccounts" :key="a.id" :class="{ 'row-disabled': !a.enabled }">
            <td class="check-cell">
              <input
                v-model="selected"
                type="checkbox"
                :value="a.id"
                :aria-label="'选择 ' + a.name"
              />
            </td>
            <td>
              <div class="account-identity">
                <span class="avatar" :class="siteMap.get(a.site_id)?.adapter">{{
                  a.name.charAt(0).toUpperCase()
                }}</span>
                <div>
                  <strong>{{ a.name }}</strong
                  ><span class="subline">{{ siteMap.get(a.site_id)?.name || '站点已删除' }}</span>
                </div>
              </div>
            </td>
            <td class="account-status">
              <StatusBadge :status="a.active_status || a.last_status" /><span
                class="subline truncate"
                :title="a.last_message"
                >{{ !hasAuth(a) ? '等待绑定登录' : a.last_message || '计划就绪' }}</span
              >
            </td>
            <td>
              <strong class="time-value">{{
                !a.enabled ? '已暂停' : a.next_run_at ? time(a.next_run_at) : '等待人工处理'
              }}</strong
              ><span class="subline">{{ scheduleLabel(a.schedule) }} · 每日随机</span>
              <span v-if="a.execution?.cooling" class="subline warning-text"
                >冷却至 {{ time(a.retry_not_before, true) }}</span
              >
            </td>
            <td class="account-automation">
              <span class="mobile-label">自动</span>
              <button
                class="toggle"
                :class="{ on: a.enabled }"
                role="switch"
                :aria-checked="a.enabled"
                :aria-label="'自动签到 ' + a.name"
                :disabled="!!a.active_run_id"
                @click="toggle(a)"
              >
                <span />
              </button>
            </td>
            <td>
              <div class="row-actions">
                <button
                  class="small-button"
                  :aria-label="'签到 ' + a.name"
                  :title="a.execution?.blocked"
                  :disabled="busy || !a.execution || !!a.execution.blocked"
                  @click="runOne(a)"
                >
                  <Icon name="play" :size="14" />{{ a.execution?.retry ? '重试' : '签到' }}</button
                ><button
                  class="icon-button"
                  :aria-label="'浏览器登录 ' + a.name"
                  title="浏览器登录"
                  :disabled="
                    !browserAvailable ||
                    !!loginBusy ||
                    (!!a.active_run_id && a.active_status !== 'waiting_user')
                  "
                  @click="login(a)"
                >
                  <Icon
                    :name="loginBusy === a.id ? 'refresh' : 'login'"
                    :class="{ spinning: loginBusy === a.id }"
                  /></button
                ><button
                  class="icon-button"
                  :aria-label="'编辑 ' + a.name"
                  title="编辑账号"
                  :disabled="!!a.active_run_id"
                  @click="editing = a"
                >
                  <Icon name="edit" /></button
                ><button
                  class="icon-button danger"
                  :aria-label="'删除 ' + a.name"
                  title="删除账号"
                  :disabled="!!a.active_run_id"
                  @click="deleting = a"
                >
                  <Icon name="trash" />
                </button>
              </div>
            </td>
          </tr>
          <tr v-if="!filtered.length">
            <td colspan="6" class="empty-row">没有匹配的账号</td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-if="pageCount > 1" class="pagination">
      <span>共 {{ filtered.length }} 个账号 · 每页 {{ pageSize }} 个</span>
      <div class="actions">
        <button class="small-button" :disabled="page === 0" @click="page--">上一页</button>
        <span>{{ page + 1 }} / {{ pageCount }}</span>
        <button class="small-button" :disabled="page + 1 >= pageCount" @click="page++">
          下一页
        </button>
      </div>
    </div>
    <div class="panel-footer">
      <span><Icon name="shield" :size="14" />账号使用独立登录会话</span
      ><span>确认成功后，当天停止执行</span>
    </div>
  </div>
  <AccountForm
    v-if="editing !== undefined"
    :account="editing"
    :sites="sites"
    :templates="templates"
    @close="editing = undefined"
    @saved="accountSaved"
  />
  <Modal v-if="deleting" title="删除账号" :busy="busy" @close="deleting = null"
    ><p>删除“{{ deleting.name }}”及其登录凭据。已生成的历史记录会保留。</p>
    <template #footer
      ><button class="button secondary" :disabled="busy" @click="deleting = null">取消</button
      ><button class="button danger-button" :disabled="busy" @click="remove">
        删除账号
      </button></template
    ></Modal
  >
  <Modal v-if="retrying" title="确认手动重试" :busy="busy" @close="retrying = null"
    ><p>
      “{{
        retrying.name
      }}”今天已经尝试过签到。请先核对站点是否已经成功；本次操作会再次尝试登录与签到。
    </p>
    <div class="notice info">
      {{ retrying.last_message || '自动重试预算之外的操作需要手动确认。' }}
    </div>
    <template #footer
      ><button class="button secondary" :disabled="busy" @click="retrying = null">取消</button
      ><button class="button primary" :disabled="busy" @click="run([retrying.id], true)">
        确认重试一次
      </button></template
    ></Modal
  >
</template>
