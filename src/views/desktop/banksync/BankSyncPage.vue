<template>
    <main-page-layout nav-items-class="my-3">
        <template #nav-items>
            <div class="mx-3 mb-2">
                <span class="text-body-medium">{{ tt('bankSync.mode.title') }}</span>
                <div class="text-body-large text-truncate mt-1">{{ currentModeName || '—' }}</div>
            </div>
            <v-divider class="my-2" />
            <li class="nav-link" :key="tab.value" v-for="tab in tabs">
                <a class="d-flex align-center cursor-pointer my-1"
                   :class="{ 'router-link-active router-link-exact-active': activeTab === tab.value }"
                   @click="switchTab(tab.value)">
                    <v-icon class="me-3" :icon="tab.icon" size="22" />
                    <span class="nav-item-title text-truncate">{{ tab.name }}</span>
                    <v-badge class="me-2" color="primary" inline :content="pendingTotal" v-if="tab.value === 'pending' && pendingTotal > 0" />
                </a>
            </li>
        </template>

        <template #content>
            <v-row class="match-height">
                <v-col cols="12">
                    <v-card>
                        <v-window class="d-flex flex-grow-1 disable-tab-transition w-100-window-container" v-model="activeTab">
                            <!-- pending -->
                            <v-window-item value="pending">
                                <v-card variant="flat" min-height="680">
                                    <template #title>
                                        <div class="title-and-toolbar d-flex align-center">
                                            <span>{{ tt('bankSync.tab.pending') }}</span>
                                            <v-btn density="compact" color="default" variant="text" class="ms-2"
                                                   :aria-label="tt('Refresh')" :icon="true" :loading="loading" @click="reload(true)">
                                                <template #loader>
                                                    <v-progress-circular indeterminate size="20"/>
                                                </template>
                                                <v-icon :icon="mdiRefresh" size="24" />
                                                <v-tooltip activator="parent">{{ tt('Refresh') }}</v-tooltip>
                                            </v-btn>
                                        </div>
                                    </template>

                                    <v-card-text v-if="loading && !pending">
                                        <v-skeleton-loader type="table-row@6" :loading="true"></v-skeleton-loader>
                                    </v-card-text>

                                    <v-card-text v-else-if="pending && isNothingPending">
                                        <v-alert type="success" variant="tonal">{{ tt('bankSync.nothingPending') }}</v-alert>
                                    </v-card-text>

                                    <template v-else-if="pending">
                                        <!-- review queue -->
                                        <v-card-text v-if="pending.review.length">
                                            <div class="d-flex align-center mb-2">
                                                <h6 class="text-title-medium font-weight-bold">{{ tt('bankSync.review.title') }}</h6>
                                                <v-chip class="ms-2" size="small">{{ pending.review.length }}</v-chip>
                                                <v-spacer />
                                                <v-btn class="ms-2" color="primary" variant="tonal" size="small"
                                                       :disabled="submitting || !reviewWithSuggestion.length"
                                                       @click="confirmAllSuggested">{{ tt('bankSync.review.confirmSuggested') }}</v-btn>
                                                <v-btn class="ms-2" color="error" variant="tonal" size="small"
                                                       :prepend-icon="mdiDeleteOutline"
                                                       :disabled="submitting || !selectedReviewIds.length"
                                                       @click="skip(selectedReviewIds)">{{ tt('bankSync.deleteSelected') }} ({{ selectedReviewIds.length }})</v-btn>
                                            </div>
                                            <v-table class="table-striped" density="comfortable">
                                                <thead>
                                                <tr>
                                                    <th style="width: 40px">
                                                        <v-checkbox-btn density="compact" :model-value="allReviewSelected" :indeterminate="!allReviewSelected && selectedReviewIds.length > 0" @update:model-value="selectAllReview" />
                                                    </th>
                                                    <th>{{ tt('Time') }}</th>
                                                    <th style="min-width: 200px">{{ tt('Description') }}</th>
                                                    <th class="text-right">{{ tt('Amount') }}</th>
                                                    <th style="min-width: 260px">{{ tt('Category') }}</th>
                                                    <th></th>
                                                </tr>
                                                </thead>
                                                <tbody>
                                                <tr :key="job.id" v-for="job in pending.review">
                                                    <td><v-checkbox-btn density="compact" v-model="reviewChecked[job.id]" /></td>
                                                    <td class="text-no-wrap">{{ formatTime(job.time) }}</td>
                                                    <td>
                                                        <div>{{ job.description || tt('Unknown') }}</div>
                                                        <div class="text-body-small text-medium-emphasis">MCC {{ job.mcc }} · {{ accountDisplayName(job.accountId) || shortBankAccountId(job.bankAccountId) }}<span v-if="job.hold"> · {{ tt('bankSync.hold') }}</span></div>
                                                    </td>
                                                    <td class="text-right text-no-wrap" :class="job.direction === 'income' ? 'text-income' : 'text-expense'">{{ formatAmount(job.amount, job.accountId) }}</td>
                                                    <td>
                                                        <two-column-select density="compact" v-bind="categorySelectProps"
                                                                           :custom-selection-primary-text="categoryDisplayName(reviewCategory[job.id])"
                                                                           :items="categoriesForDirection(job.direction)"
                                                                           v-model="reviewCategory[job.id]" />
                                                        <div class="text-body-small text-medium-emphasis mt-1" v-if="job.suggestionSource && reviewCategory[job.id] === job.suggestedCategoryId">{{ suggestionSourceName(job.suggestionSource) }}</div>
                                                    </td>
                                                    <td class="text-no-wrap">
                                                        <v-btn color="primary" variant="text" density="comfortable"
                                                               :disabled="submitting || !reviewCategory[job.id] || reviewCategory[job.id] === '0'"
                                                               @click="confirm(job.id)">{{ tt('Confirm') }}</v-btn>
                                                        <v-btn color="default" variant="text" density="comfortable" :icon="true"
                                                               :aria-label="tt('Delete')" :disabled="submitting" @click="skip([job.id])">
                                                            <v-icon :icon="mdiDeleteOutline" />
                                                            <v-tooltip activator="parent">{{ tt('Delete') }}</v-tooltip>
                                                        </v-btn>
                                                    </td>
                                                </tr>
                                                </tbody>
                                            </v-table>
                                        </v-card-text>

                                        <!-- bank accounts without mapping -->
                                        <v-card-text v-if="pending.accounts.length">
                                            <h6 class="text-title-medium font-weight-bold mb-2">{{ tt('bankSync.waitingAccounts.title') }}</h6>
                                            <p class="text-body-medium mb-3">{{ tt('bankSync.waitingAccounts.hint') }}</p>
                                            <v-table class="table-striped" density="comfortable">
                                                <tbody>
                                                <tr :key="item.source + item.bankAccountId" v-for="item in pending.accounts">
                                                    <td>
                                                        <div>{{ sourceName(item.source) }} {{ shortBankAccountId(item.bankAccountId) }}</div>
                                                        <div class="text-body-small text-medium-emphasis">{{ item.sampleDesc }} · {{ tt('bankSync.waitingJobs', { count: item.waitingJobs }) }}</div>
                                                    </td>
                                                    <td style="min-width: 260px">
                                                        <two-column-select density="compact" v-bind="accountSelectProps"
                                                                           :custom-selection-primary-text="accountDisplayName(accountChoice[item.source + item.bankAccountId])"
                                                                           :items="allVisibleCategorizedAccounts"
                                                                           v-model="accountChoice[item.source + item.bankAccountId]" />
                                                    </td>
                                                    <td style="min-width: 160px">
                                                        <v-text-field density="compact" :label="tt('Name')" :placeholder="tt('bankSync.accountNamePlaceholder')"
                                                                      v-model="accountNameChoice[item.source + item.bankAccountId]" />
                                                    </td>
                                                    <td class="text-no-wrap">
                                                        <v-btn color="primary" variant="text"
                                                               :disabled="submitting || !accountChoice[item.source + item.bankAccountId]"
                                                               @click="saveAccount(item.source, item.bankAccountId)">{{ tt('Save') }}</v-btn>
                                                    </td>
                                                </tr>
                                                </tbody>
                                            </v-table>
                                        </v-card-text>

                                        <!-- merchants without rule -->
                                        <v-card-text v-if="pending.mappingMode === 'merchant' && pending.merchants.length">
                                            <h6 class="text-title-medium font-weight-bold mb-2">{{ tt('bankSync.waitingMerchants.title') }}</h6>
                                            <v-table class="table-striped" density="comfortable">
                                                <tbody>
                                                <tr :key="merchantKey(item)" v-for="item in pending.merchants">
                                                    <td>
                                                        <div>{{ item.description || tt('Unknown') }}</div>
                                                        <div class="text-body-small text-medium-emphasis">MCC {{ item.mcc }} · {{ directionName(item.direction) }} · {{ tt('bankSync.waitingJobs', { count: item.waitingJobs }) }}</div>
                                                    </td>
                                                    <td style="min-width: 260px">
                                                        <two-column-select density="compact" v-bind="categorySelectProps"
                                                                           :custom-selection-primary-text="categoryDisplayName(merchantChoice[merchantKey(item)])"
                                                                           :items="categoriesForDirection(item.direction)"
                                                                           v-model="merchantChoice[merchantKey(item)]" />
                                                    </td>
                                                    <td>
                                                        <v-checkbox density="compact" hide-details :label="tt('bankSync.applyToMcc', { mcc: item.mcc })" v-model="merchantApplyToMcc[merchantKey(item)]" />
                                                    </td>
                                                    <td class="text-no-wrap">
                                                        <v-btn color="primary" variant="text"
                                                               :disabled="submitting || !merchantChoice[merchantKey(item)]"
                                                               @click="saveMerchantRule(item)">{{ tt('Save') }}</v-btn>
                                                    </td>
                                                </tr>
                                                </tbody>
                                            </v-table>
                                        </v-card-text>

                                        <!-- mcc without rule -->
                                        <v-card-text v-if="pending.mappingMode === 'mcc' && unresolvedMccKeys.length">
                                            <h6 class="text-title-medium font-weight-bold mb-2">{{ tt('bankSync.waitingMcc.title') }}</h6>
                                            <v-table class="table-striped" density="comfortable">
                                                <tbody>
                                                <tr :key="mccKey(item)" v-for="item in unresolvedMccKeys">
                                                    <td>
                                                        <div>MCC {{ item.key }} · {{ directionName(item.direction) }}</div>
                                                        <div class="text-body-small text-medium-emphasis">{{ item.sampleDesc }} · {{ tt('bankSync.waitingJobs', { count: item.waitingJobs }) }}</div>
                                                    </td>
                                                    <td style="min-width: 260px">
                                                        <two-column-select density="compact" v-bind="categorySelectProps"
                                                                           :custom-selection-primary-text="categoryDisplayName(mccChoice[mccKey(item)])"
                                                                           :items="categoriesForDirection(item.direction)"
                                                                           v-model="mccChoice[mccKey(item)]" />
                                                    </td>
                                                    <td class="text-no-wrap">
                                                        <v-btn color="primary" variant="text"
                                                               :disabled="submitting || !mccChoice[mccKey(item)]"
                                                               @click="saveMccRuleForKey(item)">{{ tt('Save') }}</v-btn>
                                                    </td>
                                                </tr>
                                                </tbody>
                                            </v-table>
                                        </v-card-text>

                                        <!-- failed -->
                                        <v-card-text v-if="pending.failed.length">
                                            <div class="d-flex align-center mb-2">
                                                <h6 class="text-title-medium font-weight-bold">{{ tt('bankSync.failed.title') }}</h6>
                                                <v-spacer />
                                                <v-btn color="primary" variant="tonal" size="small" :disabled="submitting"
                                                       @click="retry(pending.failed.map(job => job.id))">{{ tt('bankSync.failed.retryAll') }}</v-btn>
                                            </div>
                                            <v-table class="table-striped" density="comfortable">
                                                <tbody>
                                                <tr :key="job.id" v-for="job in pending.failed">
                                                    <td class="text-no-wrap">{{ formatTime(job.time) }}</td>
                                                    <td>
                                                        <div>{{ job.description || tt('Unknown') }}</div>
                                                        <div class="text-body-small text-error">{{ job.lastError }}</div>
                                                    </td>
                                                    <td class="text-right text-no-wrap">{{ formatAmount(job.amount, job.accountId) }}</td>
                                                    <td class="text-no-wrap">
                                                        <v-btn color="primary" variant="text" :disabled="submitting" @click="retry([job.id])">{{ tt('bankSync.retry') }}</v-btn>
                                                        <v-btn color="default" variant="text" :icon="true" :aria-label="tt('Delete')" :disabled="submitting" @click="skip([job.id])">
                                                            <v-icon :icon="mdiDeleteOutline" />
                                                        </v-btn>
                                                    </td>
                                                </tr>
                                                </tbody>
                                            </v-table>
                                        </v-card-text>
                                    </template>
                                </v-card>
                            </v-window-item>

                            <!-- rules -->
                            <v-window-item value="rules">
                                <v-card variant="flat" min-height="680">
                                    <template #title>
                                        <div class="title-and-toolbar d-flex align-center">
                                            <span>{{ tt('bankSync.tab.rules') }}</span>
                                            <v-spacer />
                                            <v-text-field class="ms-4" density="compact" max-width="260" hide-details clearable
                                                          :prepend-inner-icon="mdiMagnify" :placeholder="tt('Search')" v-model="ruleQuery" />
                                        </div>
                                    </template>

                                    <v-card-text>
                                        <h6 class="text-title-medium font-weight-bold mb-2">{{ tt('bankSync.mccRules.title') }}</h6>
                                        <v-row class="align-center" dense>
                                            <v-col cols="6" md="2"><v-text-field density="compact" type="number" label="MCC" v-model.number="newMccRule.mccFrom" /></v-col>
                                            <v-col cols="6" md="2"><v-text-field density="compact" type="number" :label="tt('bankSync.mccTo')" :placeholder="String(newMccRule.mccFrom ?? '')" v-model.number="newMccRule.mccTo" /></v-col>
                                            <v-col cols="12" md="2">
                                                <v-select density="compact" :label="tt('Type')" :items="directionItems" item-title="name" item-value="value" v-model="newMccRule.direction" />
                                            </v-col>
                                            <v-col cols="12" md="4">
                                                <two-column-select density="compact" v-bind="categorySelectProps"
                                                                   :custom-selection-primary-text="categoryDisplayName(newMccRule.categoryId)"
                                                                   :items="categoriesForDirection(newMccRule.direction)"
                                                                   v-model="newMccRule.categoryId" />
                                            </v-col>
                                            <v-col cols="12" md="2">
                                                <v-btn block color="primary" :disabled="submitting || !isNewMccRuleValid" @click="addMccRule">{{ tt('Add') }}</v-btn>
                                            </v-col>
                                        </v-row>
                                        <v-table class="table-striped mt-2" density="comfortable">
                                            <tbody>
                                            <tr v-if="!filteredMccRules.length"><td>{{ tt('None') }}</td></tr>
                                            <tr :key="rule.id" v-for="rule in filteredMccRules" :class="{ 'text-disabled': !rule.enabled }">
                                                <td class="text-no-wrap">{{ mccRangeText(rule.mccFrom, rule.mccTo) }}</td>
                                                <td>{{ directionName(rule.direction) }}</td>
                                                <td style="min-width: 260px">
                                                    <two-column-select density="compact" v-bind="categorySelectProps"
                                                                       :custom-selection-primary-text="categoryDisplayName(mccRuleEdits[rule.id]?.categoryId)"
                                                                       :items="categoriesForDirection(rule.direction)"
                                                                       v-model="mccRuleEdits[rule.id]!.categoryId" v-if="mccRuleEdits[rule.id]" />
                                                </td>
                                                <td style="min-width: 160px">
                                                    <v-text-field density="compact" hide-details :placeholder="tt('bankSync.note')" v-model="mccRuleEdits[rule.id]!.note" v-if="mccRuleEdits[rule.id]" />
                                                </td>
                                                <td>
                                                    <v-switch density="compact" hide-details color="primary" v-model="mccRuleEdits[rule.id]!.enabled" v-if="mccRuleEdits[rule.id]" />
                                                </td>
                                                <td>
                                                    <v-btn color="primary" variant="text" :disabled="submitting || !isMccRuleChanged(rule)" @click="saveMccRule(rule)">{{ tt('Save') }}</v-btn>
                                                </td>
                                            </tr>
                                            </tbody>
                                        </v-table>
                                    </v-card-text>

                                    <v-card-text>
                                        <h6 class="text-title-medium font-weight-bold mb-2">{{ tt('bankSync.merchantRules.title') }}</h6>
                                        <v-table class="table-striped" density="comfortable">
                                            <tbody>
                                            <tr v-if="!filteredMerchantRules.length"><td>{{ tt('bankSync.merchantRules.empty') }}</td></tr>
                                            <tr :key="rule.id" v-for="rule in filteredMerchantRules" :class="{ 'text-disabled': !rule.enabled }">
                                                <td>
                                                    <div>{{ rule.description }}</div>
                                                    <div class="text-body-small text-medium-emphasis">MCC {{ rule.mcc }} · {{ directionName(rule.direction) }}</div>
                                                </td>
                                                <td style="min-width: 260px">
                                                    <two-column-select density="compact" v-bind="categorySelectProps"
                                                                       :custom-selection-primary-text="categoryDisplayName(merchantRuleEdits[rule.id]?.categoryId)"
                                                                       :items="categoriesForDirection(rule.direction)"
                                                                       v-model="merchantRuleEdits[rule.id]!.categoryId" v-if="merchantRuleEdits[rule.id]" />
                                                </td>
                                                <td>
                                                    <v-switch density="compact" hide-details color="primary" v-model="merchantRuleEdits[rule.id]!.enabled" v-if="merchantRuleEdits[rule.id]" />
                                                </td>
                                                <td>
                                                    <v-btn color="primary" variant="text" :disabled="submitting || !isMerchantRuleChanged(rule)" @click="saveMerchantRuleEdit(rule)">{{ tt('Save') }}</v-btn>
                                                </td>
                                            </tr>
                                            </tbody>
                                        </v-table>
                                    </v-card-text>
                                </v-card>
                            </v-window-item>

                            <!-- account mappings -->
                            <v-window-item value="accounts">
                                <v-card variant="flat" min-height="680">
                                    <template #title>
                                        <div class="title-and-toolbar d-flex align-center">
                                            <span>{{ tt('bankSync.tab.accounts') }}</span>
                                        </div>
                                    </template>
                                    <v-card-text>
                                        <p class="text-body-medium mb-3">{{ tt('bankSync.accounts.hint') }}</p>
                                        <v-table class="table-striped" density="comfortable">
                                            <tbody>
                                            <tr v-if="!accountMappings.length"><td>{{ tt('None') }}</td></tr>
                                            <tr :key="mapping.source + mapping.bankAccountId" v-for="mapping in accountMappings">
                                                <td>
                                                    <div>{{ mapping.name || shortBankAccountId(mapping.bankAccountId) }}</div>
                                                    <div class="text-body-small text-medium-emphasis">{{ sourceName(mapping.source) }} · {{ mapping.bankAccountId }}</div>
                                                </td>
                                                <td style="min-width: 260px">
                                                    <two-column-select density="compact" v-bind="accountSelectProps"
                                                                       :custom-selection-primary-text="accountDisplayName(accountMappingEdits[mapping.source + mapping.bankAccountId]?.accountId)"
                                                                       :items="allVisibleCategorizedAccounts"
                                                                       v-model="accountMappingEdits[mapping.source + mapping.bankAccountId]!.accountId"
                                                                       v-if="accountMappingEdits[mapping.source + mapping.bankAccountId]" />
                                                </td>
                                                <td style="min-width: 160px">
                                                    <v-text-field density="compact" hide-details :placeholder="tt('Name')"
                                                                  v-model="accountMappingEdits[mapping.source + mapping.bankAccountId]!.name"
                                                                  v-if="accountMappingEdits[mapping.source + mapping.bankAccountId]" />
                                                </td>
                                                <td>
                                                    <v-btn color="primary" variant="text" :disabled="submitting || !isAccountMappingChanged(mapping)" @click="saveAccountMappingEdit(mapping)">{{ tt('Save') }}</v-btn>
                                                </td>
                                            </tr>
                                            </tbody>
                                        </v-table>
                                    </v-card-text>
                                </v-card>
                            </v-window-item>

                            <!-- settings -->
                            <v-window-item value="settings">
                                <v-card variant="flat" min-height="680">
                                    <template #title>
                                        <div class="title-and-toolbar d-flex align-center">
                                            <span>{{ tt('Settings') }}</span>
                                        </div>
                                    </template>
                                    <v-card-text>
                                        <h6 class="text-title-medium font-weight-bold mb-2">{{ tt('bankSync.mode.title') }}</h6>
                                        <v-radio-group :disabled="submitting || !settings" v-model="modeDraft">
                                            <v-radio :key="mode.value" :value="mode.value" v-for="mode in mappingModes">
                                                <template #label>
                                                    <div>
                                                        <div>{{ mode.name }}</div>
                                                        <div class="text-body-small text-medium-emphasis">{{ mode.description }}</div>
                                                    </div>
                                                </template>
                                            </v-radio>
                                        </v-radio-group>
                                        <v-btn color="primary" :disabled="submitting || !settings || modeDraft === settings.mappingMode" @click="saveMode">{{ tt('Save') }}</v-btn>
                                    </v-card-text>
                                    <v-divider />
                                    <v-card-text>
                                        <h6 class="text-title-medium font-weight-bold mb-2">{{ tt('bankSync.webhook.title') }}</h6>
                                        <template v-if="settings && settings.webhookUrl">
                                            <v-text-field readonly density="compact" :label="tt('bankSync.webhook.url')" :model-value="settings.webhookUrl">
                                                <template #append-inner>
                                                    <v-btn density="compact" variant="text" :icon="true" :aria-label="tt('Copy')" @click="copyWebhookUrl">
                                                        <v-icon :icon="mdiContentCopy" size="20" />
                                                    </v-btn>
                                                </template>
                                            </v-text-field>
                                            <p class="text-body-medium mb-3" v-if="settings.monoWebhookRegisteredTime">{{ tt('bankSync.webhook.registeredAt', { time: formatTime(settings.monoWebhookRegisteredTime) }) }}</p>
                                            <p class="text-body-medium mb-3" v-else>{{ tt('bankSync.webhook.notRegistered') }}</p>
                                            <v-row dense class="align-center">
                                                <v-col cols="12" md="8">
                                                    <v-text-field density="compact" type="password" autocomplete="off"
                                                                  :label="tt('bankSync.webhook.monoToken')"
                                                                  :hint="tt('bankSync.webhook.monoTokenHint')" persistent-hint
                                                                  v-model="monoToken" />
                                                </v-col>
                                                <v-col cols="12" md="4">
                                                    <v-btn block color="primary" :loading="registering" :disabled="submitting || !monoToken.trim()" @click="registerWebhook">{{ tt('bankSync.webhook.register') }}</v-btn>
                                                </v-col>
                                            </v-row>
                                        </template>
                                        <v-alert type="info" variant="tonal" v-else-if="settings">{{ tt('bankSync.webhook.notConfigured') }}</v-alert>
                                    </v-card-text>
                                </v-card>
                            </v-window-item>
                        </v-window>
                    </v-card>
                </v-col>
            </v-row>

            <confirm-dialog ref="confirmDialog"/>
            <snack-bar ref="snackbar" />
        </template>
    </main-page-layout>
</template>

<script setup lang="ts">
import MainPageLayout from '@/components/desktop/MainPageLayout.vue';
import ConfirmDialog from '@/components/desktop/ConfirmDialog.vue';
import SnackBar from '@/components/desktop/SnackBar.vue';

import { ref, computed, useTemplateRef, watch } from 'vue';
import { useRouter } from 'vue-router';

import { useI18n } from '@/locales/helpers.ts';
import { useBankSyncPageBase } from '@/views/base/banksync/BankSyncPageBase.ts';
import { useBankSyncStore } from '@/stores/bankSync.ts';

import type {
    BankSyncDirection,
    BankSyncMappingMode,
    BankSyncSource,
    BankSyncSettingsResponse,
    BankSyncPendingResponse,
    BankSyncUnmappedKeyResponse,
    BankSyncWaitingMerchantResponse,
    BankSyncMccRuleInfoResponse,
    BankSyncMerchantRuleInfoResponse,
    BankSyncAccountMappingInfoResponse
} from '@/models/bank_sync.ts';

import { copyTextToClipboard } from '@/lib/ui/common.ts';

import {
    mdiRefresh,
    mdiClockOutline,
    mdiFormatListChecks,
    mdiCreditCardOutline,
    mdiCogOutline,
    mdiDeleteOutline,
    mdiMagnify,
    mdiContentCopy
} from '@mdi/js';

type ConfirmDialogType = InstanceType<typeof ConfirmDialog>;
type SnackBarType = InstanceType<typeof SnackBar>;

const props = defineProps<{
    initTab?: string;
}>();

const { tt } = useI18n();
const {
    allVisibleCategorizedAccounts,
    mappingModes,
    loadReferenceData,
    categoriesForDirection,
    categoryDisplayName,
    accountDisplayName,
    formatAmount,
    formatTime,
    directionName,
    mccRangeText,
    suggestionSourceName,
    shortBankAccountId
} = useBankSyncPageBase();

const bankSyncStore = useBankSyncStore();

const confirmDialog = useTemplateRef<ConfirmDialogType>('confirmDialog');
const snackbar = useTemplateRef<SnackBarType>('snackbar');

const BANK_SYNC_TABS = ['pending', 'rules', 'accounts', 'settings'];

function validTab(tab?: string): string {
    return tab && BANK_SYNC_TABS.includes(tab) ? tab : 'pending';
}

const router = useRouter();
const activeTab = ref<string>(validTab(props.initTab));
const loading = ref<boolean>(true);
const submitting = ref<boolean>(false);
const registering = ref<boolean>(false);

const settings = ref<BankSyncSettingsResponse | null>(null);
const pending = ref<BankSyncPendingResponse | null>(null);
const mccRules = ref<BankSyncMccRuleInfoResponse[]>([]);
const merchantRules = ref<BankSyncMerchantRuleInfoResponse[]>([]);
const accountMappings = ref<BankSyncAccountMappingInfoResponse[]>([]);

// per-row choices, keyed by job id / source+bank account / merchant / mcc key
const reviewCategory = ref<Record<string, string>>({});
const reviewChecked = ref<Record<string, boolean>>({});
const accountChoice = ref<Record<string, string>>({});
const accountNameChoice = ref<Record<string, string>>({});
const merchantChoice = ref<Record<string, string>>({});
const merchantApplyToMcc = ref<Record<string, boolean>>({});
const mccChoice = ref<Record<string, string>>({});
const mccRuleEdits = ref<Record<string, { categoryId: string, enabled: boolean, note: string }>>({});
const merchantRuleEdits = ref<Record<string, { categoryId: string, enabled: boolean }>>({});
const accountMappingEdits = ref<Record<string, { accountId: string, name: string }>>({});

const modeDraft = ref<BankSyncMappingMode>('mcc');
const monoToken = ref<string>('');
const ruleQuery = ref<string>('');
const newMccRule = ref<{ mccFrom: number | null, mccTo: number | null, direction: BankSyncDirection, categoryId: string }>({
    mccFrom: null,
    mccTo: null,
    direction: 'expense',
    categoryId: ''
});

const categorySelectProps = {
    primaryKeyField: 'id', primaryValueField: 'id', primaryTitleField: 'name',
    primaryIconField: 'icon', primaryIconTypeField: 'iconType', primaryIconType: 'category', primaryColorField: 'color',
    primaryHiddenField: 'hidden', primarySubItemsField: 'subCategories',
    secondaryKeyField: 'id', secondaryValueField: 'id', secondaryTitleField: 'name',
    secondaryIconField: 'icon', secondaryIconTypeField: 'iconType', secondaryIconType: 'category', secondaryColorField: 'color',
    secondaryHiddenField: 'hidden',
    enableFilter: true, filterPlaceholder: tt('Find category'), filterNoItemsText: tt('No available category'),
    showSelectionPrimaryText: true, placeholder: tt('Category')
};

const accountSelectProps = {
    primaryKeyField: 'id', primaryValueField: 'category', primaryTitleField: 'name', primaryFooterField: 'displayBalance',
    primaryIconField: 'icon', primaryIconTypeField: 'iconType', primaryIconType: 'account', primarySubItemsField: 'accounts',
    primaryTitleI18n: true,
    secondaryKeyField: 'id', secondaryValueField: 'id', secondaryTitleField: 'name', secondaryFooterField: 'displayBalance',
    secondaryIconField: 'icon', secondaryIconTypeField: 'iconType', secondaryIconType: 'account', secondaryColorField: 'color',
    enableFilter: true, filterPlaceholder: tt('Find account'), filterNoItemsText: tt('No available account'),
    placeholder: tt('Account')
};

const tabs = computed(() => [
    { value: 'pending', name: tt('bankSync.tab.pending'), icon: mdiClockOutline },
    { value: 'rules', name: tt('bankSync.tab.rules'), icon: mdiFormatListChecks },
    { value: 'accounts', name: tt('bankSync.tab.accounts'), icon: mdiCreditCardOutline },
    { value: 'settings', name: tt('Settings'), icon: mdiCogOutline }
]);

const directionItems = computed(() => [
    { value: 'expense', name: tt('Expense') },
    { value: 'income', name: tt('Income') }
]);

const currentModeName = computed<string>(() => {
    const mode = mappingModes.value.find(m => settings.value && m.value === settings.value.mappingMode);
    return mode ? mode.name : '';
});

const unresolvedMccKeys = computed<BankSyncUnmappedKeyResponse[]>(() => pending.value ? pending.value.mccKeys.filter(key => !key.resolved && key.waitingJobs > 0) : []);

const isNothingPending = computed<boolean>(() => {
    if (!pending.value) {
        return false;
    }

    const p = pending.value;
    const merchants = p.mappingMode === 'merchant' ? p.merchants.length : 0;
    const mccKeys = p.mappingMode === 'mcc' ? unresolvedMccKeys.value.length : 0;

    return !p.review.length && !p.accounts.length && !p.failed.length && !merchants && !mccKeys;
});

const pendingTotal = computed<number>(() => bankSyncStore.totalPendingCount);
const selectedReviewIds = computed<string[]>(() => pending.value ? pending.value.review.filter(job => reviewChecked.value[job.id]).map(job => job.id) : []);
const allReviewSelected = computed<boolean>(() => !!pending.value && pending.value.review.length > 0 && selectedReviewIds.value.length === pending.value.review.length);
const reviewWithSuggestion = computed(() => pending.value ? pending.value.review.filter(job => reviewCategory.value[job.id] && reviewCategory.value[job.id] !== '0') : []);

const isNewMccRuleValid = computed<boolean>(() => {
    const rule = newMccRule.value;
    const from = rule.mccFrom;
    const to = rule.mccTo ?? rule.mccFrom;

    return from !== null && to !== null && from >= 0 && to <= 9999 && from <= to && !!rule.categoryId && rule.categoryId !== '0';
});

function matchesQuery(...texts: string[]): boolean {
    const query = (ruleQuery.value || '').trim().toLowerCase();
    return !query || texts.some(text => text.toLowerCase().includes(query));
}

const filteredMccRules = computed(() => mccRules.value.filter(rule => matchesQuery(mccRangeText(rule.mccFrom, rule.mccTo), rule.note, categoryDisplayName(rule.categoryId))));
const filteredMerchantRules = computed(() => merchantRules.value.filter(rule => matchesQuery(rule.description, String(rule.mcc), categoryDisplayName(rule.categoryId))));

function sourceName(source: BankSyncSource): string {
    return source === 'mono' ? 'Monobank' : source;
}

function merchantKey(item: BankSyncWaitingMerchantResponse): string {
    return `${item.mcc}|${item.direction}|${item.description}`;
}

function mccKey(item: BankSyncUnmappedKeyResponse): string {
    return `${item.key}|${item.direction}`;
}

function handleError(error: { processed?: boolean, message?: string }): void {
    if (!error.processed) {
        snackbar.value?.showError(error as { message: string });
    }
}

function reload(force: boolean): Promise<void> {
    loading.value = true;

    return Promise.all([
        loadReferenceData(force),
        bankSyncStore.loadSettings(),
        bankSyncStore.loadPending(),
        bankSyncStore.loadMccRules(),
        bankSyncStore.loadMerchantRules(),
        bankSyncStore.loadAccountMappings()
    ]).then(([, loadedSettings, loadedPending, loadedMccRules, loadedMerchantRules, loadedAccountMappings]) => {
        settings.value = loadedSettings;
        modeDraft.value = loadedSettings.mappingMode;
        pending.value = loadedPending;
        mccRules.value = loadedMccRules;
        merchantRules.value = loadedMerchantRules;
        accountMappings.value = loadedAccountMappings;

        const categories: Record<string, string> = {};
        for (const job of loadedPending.review) {
            // keep what the user already picked, otherwise start from the suggestion
            categories[job.id] = reviewCategory.value[job.id] || (job.suggestedCategoryId !== '0' ? job.suggestedCategoryId : '');
        }
        reviewCategory.value = categories;
        reviewChecked.value = Object.fromEntries(Object.entries(reviewChecked.value).filter(([id]) => id in categories));

        mccRuleEdits.value = Object.fromEntries(loadedMccRules.map(rule => [rule.id, { categoryId: rule.categoryId, enabled: rule.enabled, note: rule.note }]));
        merchantRuleEdits.value = Object.fromEntries(loadedMerchantRules.map(rule => [rule.id, { categoryId: rule.categoryId, enabled: rule.enabled }]));
        accountMappingEdits.value = Object.fromEntries(loadedAccountMappings.map(m => [m.source + m.bankAccountId, { accountId: m.accountId, name: m.name }]));

        loading.value = false;

        if (force) {
            snackbar.value?.showMessage('bankSync.dataUpdated');
        }
    }).catch(error => {
        loading.value = false;
        handleError(error);
    });
}

// runs an action, shows how many waiting transactions it may move, then reloads
function submit(action: () => Promise<{ queued?: number } | unknown>, successMessage?: string): void {
    submitting.value = true;

    action().then(result => {
        submitting.value = false;
        const queued = result && typeof result === 'object' && 'queued' in result ? (result as { queued: number }).queued : 0;

        if (queued > 0) {
            snackbar.value?.showMessage('bankSync.queued', { count: queued });
        } else if (successMessage) {
            snackbar.value?.showMessage(successMessage);
        }

        reload(false);
    }).catch(error => {
        submitting.value = false;
        handleError(error);
        reload(false);
    });
}

function selectAllReview(value: boolean | null): void {
    if (!pending.value) {
        return;
    }

    reviewChecked.value = Object.fromEntries(pending.value.review.map(job => [job.id, !!value]));
}

function confirm(jobId: string): void {
    const categoryId = reviewCategory.value[jobId];

    if (categoryId) {
        submit(() => bankSyncStore.confirmJob(jobId, categoryId), 'bankSync.review.confirmed');
    }
}

function confirmAllSuggested(): void {
    const jobs = reviewWithSuggestion.value.map(job => ({ id: job.id, categoryId: reviewCategory.value[job.id] as string }));

    confirmDialog.value?.open('bankSync.review.confirmAllQuestion', { count: jobs.length }).then(() => {
        // sequentially: each confirm is guarded on the server, a failure stops the rest
        submit(() => jobs.reduce<Promise<unknown>>((chain, job) => chain.then(() => bankSyncStore.confirmJob(job.id, job.categoryId)), Promise.resolve()), 'bankSync.review.confirmed');
    });
}

function skip(ids: string[]): void {
    confirmDialog.value?.open('bankSync.deleteQuestion', { count: ids.length }).then(() => {
        submit(() => bankSyncStore.skipJobs(ids), 'bankSync.deleted');
    });
}

function retry(ids: string[]): void {
    submit(() => bankSyncStore.retryJobs(ids));
}

function saveAccount(source: BankSyncSource, bankAccountId: string): void {
    const key = source + bankAccountId;
    const accountId = accountChoice.value[key];

    if (accountId) {
        submit(() => bankSyncStore.saveAccountMapping({ source, bankAccountId, accountId, name: accountNameChoice.value[key] || '' }), 'bankSync.saved');
    }
}

function saveMerchantRule(item: BankSyncWaitingMerchantResponse): void {
    const key = merchantKey(item);
    const categoryId = merchantChoice.value[key];

    if (categoryId) {
        submit(() => bankSyncStore.addMerchantRule({
            mcc: item.mcc,
            direction: item.direction,
            description: item.description,
            categoryId,
            applyToMcc: !!merchantApplyToMcc.value[key]
        }), 'bankSync.saved');
    }
}

function saveMccRuleForKey(item: BankSyncUnmappedKeyResponse): void {
    const categoryId = mccChoice.value[mccKey(item)];
    const mcc = parseInt(item.key, 10);

    if (categoryId && !isNaN(mcc)) {
        submit(() => bankSyncStore.addMccRule({ mccFrom: mcc, mccTo: mcc, direction: item.direction, categoryId }), 'bankSync.saved');
    }
}

function addMccRule(): void {
    if (!isNewMccRuleValid.value) {
        return;
    }

    const rule = newMccRule.value;
    const mccFrom = rule.mccFrom as number;

    submit(() => bankSyncStore.addMccRule({
        mccFrom,
        mccTo: rule.mccTo ?? mccFrom,
        direction: rule.direction,
        categoryId: rule.categoryId
    }).then(result => {
        newMccRule.value = { mccFrom: null, mccTo: null, direction: rule.direction, categoryId: '' };
        return result;
    }), 'bankSync.saved');
}

function isMccRuleChanged(rule: BankSyncMccRuleInfoResponse): boolean {
    const edit = mccRuleEdits.value[rule.id];
    return !!edit && (edit.categoryId !== rule.categoryId || edit.enabled !== rule.enabled || edit.note !== rule.note);
}

function saveMccRule(rule: BankSyncMccRuleInfoResponse): void {
    const edit = mccRuleEdits.value[rule.id];

    if (edit) {
        submit(() => bankSyncStore.modifyMccRule({ id: rule.id, categoryId: edit.categoryId, enabled: edit.enabled, note: edit.note }), 'bankSync.saved');
    }
}

function isMerchantRuleChanged(rule: BankSyncMerchantRuleInfoResponse): boolean {
    const edit = merchantRuleEdits.value[rule.id];
    return !!edit && (edit.categoryId !== rule.categoryId || edit.enabled !== rule.enabled);
}

function saveMerchantRuleEdit(rule: BankSyncMerchantRuleInfoResponse): void {
    const edit = merchantRuleEdits.value[rule.id];

    if (edit) {
        submit(() => bankSyncStore.modifyMerchantRule({ id: rule.id, categoryId: edit.categoryId, enabled: edit.enabled }), 'bankSync.saved');
    }
}

function isAccountMappingChanged(mapping: BankSyncAccountMappingInfoResponse): boolean {
    const edit = accountMappingEdits.value[mapping.source + mapping.bankAccountId];
    return !!edit && (edit.accountId !== mapping.accountId || edit.name !== mapping.name);
}

function saveAccountMappingEdit(mapping: BankSyncAccountMappingInfoResponse): void {
    const edit = accountMappingEdits.value[mapping.source + mapping.bankAccountId];

    if (edit) {
        submit(() => bankSyncStore.saveAccountMapping({ source: mapping.source, bankAccountId: mapping.bankAccountId, accountId: edit.accountId, name: edit.name }), 'bankSync.saved');
    }
}

function saveMode(): void {
    submit(() => bankSyncStore.updateMappingMode(modeDraft.value), 'bankSync.saved');
}

function registerWebhook(): void {
    registering.value = true;
    submitting.value = true;

    bankSyncStore.registerMonoWebhook(monoToken.value.trim()).then(result => {
        registering.value = false;
        submitting.value = false;
        monoToken.value = ''; // never keep the token around
        settings.value = result;
        snackbar.value?.showMessage('bankSync.webhook.registered');
    }).catch(error => {
        registering.value = false;
        submitting.value = false;
        handleError(error);
    });
}

function copyWebhookUrl(): void {
    if (settings.value && settings.value.webhookUrl) {
        copyTextToClipboard(settings.value.webhookUrl);
        snackbar.value?.showMessage('bankSync.webhook.copied');
    }
}

// every tab is its own history entry, so the browser back button returns to the previous tab
function switchTab(tab: string): void {
    if (tab !== activeTab.value) {
        router.push({ path: '/bank_sync', query: { tab } });
    }
}

watch(() => props.initTab, tab => {
    activeTab.value = validTab(tab);
});

watch(() => newMccRule.value.direction, () => {
    newMccRule.value.categoryId = '';
});

reload(false);
</script>
