<template>
    <f7-page ptr @ptr:refresh="reload" @page:afterin="onPageAfterIn">
        <f7-navbar>
            <f7-nav-left v-if="!selectMode"><f7-link icon="icon-back" class="icon-only" :aria-label="tt('Back')" @click="goBack"></f7-link></f7-nav-left>
            <f7-nav-left v-else>
                <f7-link icon-f7="xmark" :aria-label="tt('Cancel')" @click="exitSelectMode"></f7-link>
            </f7-nav-left>
            <f7-nav-title :title="selectMode ? tt('bankSync.selectedCount', { count: selectedIds.length }) : tt('bankSync.title')"></f7-nav-title>
            <f7-nav-right class="navbar-compact-icons">
                <f7-link icon-f7="trash" :class="{ 'disabled': submitting || !selectedIds.length }" :aria-label="tt('Delete')" @click="skip(selectedIds)" v-if="selectMode"></f7-link>
                <f7-link icon-f7="ellipsis" :class="{ 'disabled': loading }" :aria-label="tt('More')" @click="showMoreActionSheet = true" v-else></f7-link>
            </f7-nav-right>
        </f7-navbar>

        <f7-list strong inset dividers class="margin-top skeleton-text" v-if="loading && !pending">
            <f7-list-item title="Transaction" after="0.00" :key="itemIdx" v-for="itemIdx in [ 1, 2, 3, 4 ]"></f7-list-item>
        </f7-list>

        <f7-list strong inset dividers class="margin-top" v-else-if="pending && isNothingPending">
            <f7-list-item :title="tt('bankSync.nothingPending')"></f7-list-item>
        </f7-list>

        <template v-if="pending">
            <!-- review queue -->
            <template v-if="pending.review.length">
                <f7-block-title class="margin-top">{{ tt('bankSync.review.title') }} ({{ pending.review.length }})</f7-block-title>
                <f7-list strong inset dividers media-list class="margin-vertical-half">
                    <f7-list-item swipeout
                                  :key="job.id" v-for="job in pending.review"
                                  :checkbox="selectMode" :checked="!!checked[job.id]"
                                  :link="selectMode ? undefined : '#'" no-chevron
                                  :title="job.description || tt('Unknown')"
                                  :after="formatAmount(job.amount, job.accountId)"
                                  :subtitle="categoryDisplayName(job.suggestedCategoryId) || tt('bankSync.review.noSuggestion')"
                                  :text="`${formatTime(job.time)} · MCC ${job.mcc}`"
                                  @change="checked[job.id] = !checked[job.id]"
                                  @taphold="enterSelectMode(job.id)"
                                  @click="selectMode ? undefined : openReviewCategory(job)">
                        <f7-swipeout-actions right v-if="!selectMode">
                            <f7-swipeout-button color="green" close :class="{ 'disabled': !hasSuggestion(job) }" :text="tt('Confirm')" @click="confirm(job.id, job.suggestedCategoryId)"></f7-swipeout-button>
                            <f7-swipeout-button color="red" close :aria-label="tt('Delete')" @click="skip([job.id])">
                                <f7-icon f7="trash"></f7-icon>
                            </f7-swipeout-button>
                        </f7-swipeout-actions>
                    </f7-list-item>
                </f7-list>
                <f7-block class="margin-vertical-half no-padding-vertical" v-if="!selectMode && reviewWithSuggestion.length">
                    <f7-button tonal small :class="{ 'disabled': submitting }" @click="confirmAllSuggested">{{ tt('bankSync.review.confirmSuggested') }} ({{ reviewWithSuggestion.length }})</f7-button>
                </f7-block>
            </template>

            <!-- bank accounts without mapping -->
            <template v-if="pending.accounts.length">
                <f7-block-title>{{ tt('bankSync.waitingAccounts.title') }}</f7-block-title>
                <f7-list strong inset dividers media-list class="margin-vertical-half">
                    <f7-list-item link="#" :key="item.source + item.bankAccountId" v-for="item in pending.accounts"
                                  :title="`Monobank ${shortBankAccountId(item.bankAccountId)}`"
                                  :text="item.sampleDesc"
                                  :after="tt('bankSync.waitingJobs', { count: item.waitingJobs })"
                                  @click="openAccountSheet(item.source, item.bankAccountId)"></f7-list-item>
                </f7-list>
            </template>

            <!-- merchants without rule -->
            <template v-if="pending.mappingMode === 'merchant' && pending.merchants.length">
                <f7-block-title>{{ tt('bankSync.waitingMerchants.title') }}</f7-block-title>
                <f7-list strong inset dividers media-list class="margin-vertical-half">
                    <f7-list-item link="#" :key="`${item.mcc}|${item.direction}|${item.description}`" v-for="item in pending.merchants"
                                  :title="item.description || tt('Unknown')"
                                  :text="`MCC ${item.mcc} · ${directionName(item.direction)}`"
                                  :after="tt('bankSync.waitingJobs', { count: item.waitingJobs })"
                                  @click="openMerchantCategory(item)"></f7-list-item>
                </f7-list>
            </template>

            <!-- mcc without rule -->
            <template v-if="pending.mappingMode === 'mcc' && unresolvedMccKeys.length">
                <f7-block-title>{{ tt('bankSync.waitingMcc.title') }}</f7-block-title>
                <f7-list strong inset dividers media-list class="margin-vertical-half">
                    <f7-list-item link="#" :key="`${item.key}|${item.direction}`" v-for="item in unresolvedMccKeys"
                                  :title="`MCC ${item.key} · ${directionName(item.direction)}`"
                                  :text="item.sampleDesc"
                                  :after="tt('bankSync.waitingJobs', { count: item.waitingJobs })"
                                  @click="openMccCategory(item)"></f7-list-item>
                </f7-list>
            </template>

            <!-- failed -->
            <template v-if="pending.failed.length">
                <f7-block-title>{{ tt('bankSync.failed.title') }}</f7-block-title>
                <f7-list strong inset dividers media-list class="margin-vertical-half">
                    <f7-list-item swipeout :key="job.id" v-for="job in pending.failed"
                                  :title="job.description || tt('Unknown')"
                                  :after="formatAmount(job.amount, job.accountId)"
                                  :text="job.lastError">
                        <f7-swipeout-actions right>
                            <f7-swipeout-button color="orange" close :text="tt('bankSync.retry')" @click="retry([job.id])"></f7-swipeout-button>
                            <f7-swipeout-button color="red" close :aria-label="tt('Delete')" @click="skip([job.id])">
                                <f7-icon f7="trash"></f7-icon>
                            </f7-swipeout-button>
                        </f7-swipeout-actions>
                    </f7-list-item>
                </f7-list>
            </template>
        </template>

        <tree-view-selection-sheet primary-key-field="id" primary-title-field="name"
                                   primary-icon-field="icon" primary-icon-type-field="iconType" primary-icon-type="category" primary-color-field="color"
                                   primary-hidden-field="hidden" primary-sub-items-field="subCategories"
                                   secondary-key-field="id" secondary-value-field="id" secondary-title-field="name"
                                   secondary-icon-field="icon" secondary-icon-type-field="iconType" secondary-icon-type="category" secondary-color-field="color"
                                   secondary-hidden-field="hidden"
                                   :enable-filter="true" :filter-placeholder="tt('Find category')" :filter-no-items-text="tt('No available category')"
                                   :items="categorySheetItems"
                                   v-model:show="showCategorySheet"
                                   :model-value="categorySheetValue"
                                   @update:model-value="onCategorySelected">
        </tree-view-selection-sheet>

        <two-column-list-item-selection-sheet primary-key-field="id" primary-value-field="category"
                                              primary-title-field="name" primary-footer-field="displayBalance"
                                              primary-icon-field="icon" primary-icon-type-field="iconType" primary-icon-type="account"
                                              primary-sub-items-field="accounts"
                                              :primary-title-i18n="true"
                                              secondary-key-field="id" secondary-value-field="id"
                                              secondary-title-field="name" secondary-footer-field="displayBalance"
                                              secondary-icon-field="icon" secondary-icon-type-field="iconType" secondary-icon-type="account" secondary-color-field="color"
                                              :enable-filter="true" :filter-placeholder="tt('Find account')" :filter-no-items-text="tt('No available account')"
                                              :items="allVisibleCategorizedAccounts"
                                              v-model:show="showAccountSheet"
                                              :model-value="''"
                                              @update:model-value="onAccountSelected">
        </two-column-list-item-selection-sheet>

        <f7-actions close-by-outside-click close-on-escape :opened="showMoreActionSheet" @actions:closed="showMoreActionSheet = false">
            <f7-actions-group>
                <f7-actions-button :class="{ 'disabled': !pending || !pending.review.length }" @click="enterSelectMode()">{{ tt('bankSync.selectToDelete') }}</f7-actions-button>
                <f7-actions-button @click="f7router.navigate('/bank_sync/rules')">{{ tt('bankSync.tab.rules') }}</f7-actions-button>
                <f7-actions-button @click="f7router.navigate('/bank_sync/settings')">{{ tt('Settings') }}</f7-actions-button>
            </f7-actions-group>
            <f7-actions-group>
                <f7-actions-button bold close>{{ tt('Cancel') }}</f7-actions-button>
            </f7-actions-group>
        </f7-actions>

        <f7-actions close-by-outside-click close-on-escape :opened="showMerchantScopeSheet" @actions:closed="showMerchantScopeSheet = false">
            <f7-actions-group>
                <f7-actions-label>{{ tt('bankSync.merchantScopeQuestion') }}</f7-actions-label>
                <f7-actions-button @click="saveMerchantRule(false)">{{ tt('bankSync.onlyThisMerchant') }}</f7-actions-button>
                <f7-actions-button @click="saveMerchantRule(true)">{{ tt('bankSync.applyToMcc', { mcc: currentMerchant ? currentMerchant.mcc : '' }) }}</f7-actions-button>
            </f7-actions-group>
            <f7-actions-group>
                <f7-actions-button bold close>{{ tt('Cancel') }}</f7-actions-button>
            </f7-actions-group>
        </f7-actions>
    </f7-page>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue';
import type { Router } from 'framework7/types';

import { useI18n } from '@/locales/helpers.ts';
import { useI18nUIComponents, showLoading, hideLoading } from '@/lib/ui/mobile.ts';
import { useBankSyncPageBase, goBackToBankSyncParent } from '@/views/base/banksync/BankSyncPageBase.ts';
import { useBankSyncStore } from '@/stores/bankSync.ts';

import type { TransactionCategory } from '@/models/transaction_category.ts';
import type {
    BankSyncSource,
    BankSyncJobInfoResponse,
    BankSyncPendingResponse,
    BankSyncUnmappedKeyResponse,
    BankSyncWaitingMerchantResponse
} from '@/models/bank_sync.ts';

const props = defineProps<{
    f7router: Router.Router;
}>();

const f7router = props.f7router;

const { tt } = useI18n();
const { showToast, showConfirm } = useI18nUIComponents();
const {
    allVisibleCategorizedAccounts,
    loadReferenceData,
    categoriesForDirection,
    categoryDisplayName,
    formatAmount,
    formatTime,
    directionName,
    shortBankAccountId
} = useBankSyncPageBase();

const bankSyncStore = useBankSyncStore();

const loading = ref<boolean>(true);
const submitting = ref<boolean>(false);
const pending = ref<BankSyncPendingResponse | null>(null);
const selectMode = ref<boolean>(false);
const checked = ref<Record<string, boolean>>({});
const showMoreActionSheet = ref<boolean>(false);

// one category sheet serves review, merchant and mcc rows: target says what the choice is for
type CategoryTarget = { kind: 'review', job: BankSyncJobInfoResponse } | { kind: 'merchant', merchant: BankSyncWaitingMerchantResponse } | { kind: 'mcc', key: BankSyncUnmappedKeyResponse };
const categoryTarget = ref<CategoryTarget | null>(null);
const showCategorySheet = ref<boolean>(false);
const showAccountSheet = ref<boolean>(false);
const showMerchantScopeSheet = ref<boolean>(false);
const accountTarget = ref<{ source: BankSyncSource, bankAccountId: string } | null>(null);
const currentMerchant = ref<BankSyncWaitingMerchantResponse | null>(null);
const merchantCategoryId = ref<string>('');

const unresolvedMccKeys = computed<BankSyncUnmappedKeyResponse[]>(() => pending.value ? pending.value.mccKeys.filter(key => !key.resolved && key.waitingJobs > 0) : []);
const selectedIds = computed<string[]>(() => pending.value ? pending.value.review.filter(job => checked.value[job.id]).map(job => job.id) : []);
const reviewWithSuggestion = computed<BankSyncJobInfoResponse[]>(() => pending.value ? pending.value.review.filter(hasSuggestion) : []);

const isNothingPending = computed<boolean>(() => {
    const p = pending.value;

    if (!p) {
        return false;
    }

    const merchants = p.mappingMode === 'merchant' ? p.merchants.length : 0;
    const mccKeys = p.mappingMode === 'mcc' ? unresolvedMccKeys.value.length : 0;

    return !p.review.length && !p.accounts.length && !p.failed.length && !merchants && !mccKeys;
});

const categorySheetItems = computed<TransactionCategory[]>(() => {
    const target = categoryTarget.value;

    if (!target) {
        return [];
    }

    if (target.kind === 'review') {
        return categoriesForDirection(target.job.direction);
    } else if (target.kind === 'merchant') {
        return categoriesForDirection(target.merchant.direction);
    } else {
        return categoriesForDirection(target.key.direction);
    }
});

const categorySheetValue = computed<string>(() => {
    const target = categoryTarget.value;
    return target && target.kind === 'review' && hasSuggestion(target.job) ? target.job.suggestedCategoryId : '';
});

function hasSuggestion(job: BankSyncJobInfoResponse): boolean {
    return !!job.suggestedCategoryId && job.suggestedCategoryId !== '0';
}

function reload(done?: () => void): void {
    loading.value = true;

    Promise.all([
        loadReferenceData(!!done),
        bankSyncStore.loadPending()
    ]).then(([, loadedPending]) => {
        pending.value = loadedPending;
        loading.value = false;
        done?.();
    }).catch(error => {
        loading.value = false;
        done?.();

        if (!error.processed) {
            showToast(error.message || error);
        }
    });
}

function run(action: () => Promise<unknown>, successMessage?: string): void {
    submitting.value = true;
    showLoading();

    action().then(result => {
        submitting.value = false;
        hideLoading();
        const queued = result && typeof result === 'object' && 'queued' in result ? (result as { queued: number }).queued : 0;

        if (queued > 0) {
            showToast(tt('bankSync.queued', { count: queued }));
        } else if (successMessage) {
            showToast(successMessage);
        }

        reload();
    }).catch(error => {
        submitting.value = false;
        hideLoading();

        if (!error.processed) {
            showToast(error.message || error);
        }

        reload();
    });
}

function enterSelectMode(jobId?: string): void {
    selectMode.value = true;
    checked.value = jobId ? { [jobId]: true } : {};
}

function exitSelectMode(): void {
    selectMode.value = false;
    checked.value = {};
}

function openReviewCategory(job: BankSyncJobInfoResponse): void {
    categoryTarget.value = { kind: 'review', job };
    showCategorySheet.value = true;
}

function openMerchantCategory(merchant: BankSyncWaitingMerchantResponse): void {
    categoryTarget.value = { kind: 'merchant', merchant };
    showCategorySheet.value = true;
}

function openMccCategory(key: BankSyncUnmappedKeyResponse): void {
    categoryTarget.value = { kind: 'mcc', key };
    showCategorySheet.value = true;
}

function onCategorySelected(value: unknown): void {
    const target = categoryTarget.value;
    const categoryId = String(value || '');

    if (!target || !categoryId || categoryId === '0') {
        return;
    }

    if (target.kind === 'review') {
        confirm(target.job.id, categoryId);
    } else if (target.kind === 'merchant') {
        currentMerchant.value = target.merchant;
        merchantCategoryId.value = categoryId;
        showMerchantScopeSheet.value = true;
    } else {
        const mcc = parseInt(target.key.key, 10);
        run(() => bankSyncStore.addMccRule({ mccFrom: mcc, mccTo: mcc, direction: target.key.direction, categoryId }), 'bankSync.saved');
    }
}

function saveMerchantRule(applyToMcc: boolean): void {
    const merchant = currentMerchant.value;
    showMerchantScopeSheet.value = false;

    if (!merchant || !merchantCategoryId.value) {
        return;
    }

    run(() => bankSyncStore.addMerchantRule({
        mcc: merchant.mcc,
        direction: merchant.direction,
        description: merchant.description,
        categoryId: merchantCategoryId.value,
        applyToMcc
    }), 'bankSync.saved');
}

function openAccountSheet(source: BankSyncSource, bankAccountId: string): void {
    accountTarget.value = { source, bankAccountId };
    showAccountSheet.value = true;
}

function onAccountSelected(value: unknown): void {
    const target = accountTarget.value;
    const accountId = String(value || '');

    if (target && accountId && accountId !== '0') {
        run(() => bankSyncStore.saveAccountMapping({ source: target.source, bankAccountId: target.bankAccountId, accountId, name: '' }), 'bankSync.saved');
    }
}

function confirm(jobId: string, categoryId: string): void {
    if (categoryId && categoryId !== '0') {
        run(() => bankSyncStore.confirmJob(jobId, categoryId), 'bankSync.review.confirmed');
    }
}

function confirmAllSuggested(): void {
    const jobs = reviewWithSuggestion.value.map(job => ({ id: job.id, categoryId: job.suggestedCategoryId }));

    showConfirm(tt('bankSync.review.confirmAllQuestion', { count: jobs.length }), () => {
        run(() => jobs.reduce<Promise<unknown>>((chain, job) => chain.then(() => bankSyncStore.confirmJob(job.id, job.categoryId)), Promise.resolve()), 'bankSync.review.confirmed');
    });
}

function skip(ids: string[]): void {
    if (!ids.length) {
        return;
    }

    showConfirm(tt('bankSync.deleteQuestion', { count: ids.length }), () => {
        exitSelectMode();
        run(() => bankSyncStore.skipJobs(ids), 'bankSync.deleted');
    });
}

function retry(ids: string[]): void {
    run(() => bankSyncStore.retryJobs(ids));
}

function onPageAfterIn(): void {
    if (!loading.value) {
        reload();
    }
}

reload();

function goBack(): void {
    goBackToBankSyncParent(props.f7router, '/settings');
}
</script>
