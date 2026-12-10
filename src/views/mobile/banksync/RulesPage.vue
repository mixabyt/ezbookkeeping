<template>
    <f7-page with-subnavbar ptr @ptr:refresh="reload">
        <f7-navbar>
            <f7-nav-left><f7-link icon="icon-back" class="icon-only" :aria-label="tt('Back')" @click="goBack"></f7-link></f7-nav-left>
            <f7-nav-title :title="tt('bankSync.tab.rules')"></f7-nav-title>
            <f7-nav-right class="navbar-compact-icons">
                <f7-link icon-f7="plus" :class="{ 'disabled': loading }" :aria-label="tt('Add')" @click="openNewMccRule" v-if="activeTab === 'mcc'"></f7-link>
            </f7-nav-right>
            <f7-subnavbar>
                <f7-segmented strong>
                    <f7-button :active="activeTab === 'mcc'" @click="activeTab = 'mcc'">MCC</f7-button>
                    <f7-button :active="activeTab === 'merchant'" @click="activeTab = 'merchant'">{{ tt('bankSync.merchants') }}</f7-button>
                    <f7-button :active="activeTab === 'accounts'" @click="activeTab = 'accounts'">{{ tt('bankSync.cards') }}</f7-button>
                </f7-segmented>
            </f7-subnavbar>
        </f7-navbar>

        <f7-list strong inset dividers class="margin-top skeleton-text" v-if="loading">
            <f7-list-item title="Rule" after="Category" :key="itemIdx" v-for="itemIdx in [ 1, 2, 3 ]"></f7-list-item>
        </f7-list>

        <template v-else>
            <f7-list strong inset dividers media-list class="margin-top" v-if="activeTab === 'mcc'">
                <f7-list-item :title="tt('None')" v-if="!mccRules.length"></f7-list-item>
                <f7-list-item link="#" :key="rule.id" v-for="rule in mccRules"
                              :class="{ 'disabled-rule': !rule.enabled }"
                              :title="`${mccRangeText(rule.mccFrom, rule.mccTo)} · ${directionName(rule.direction)}`"
                              :subtitle="categoryDisplayName(rule.categoryId)"
                              :text="rule.note"
                              :after="rule.enabled ? '' : tt('Disabled')"
                              @click="openMccRuleActions(rule)"></f7-list-item>
            </f7-list>

            <f7-list strong inset dividers media-list class="margin-top" v-if="activeTab === 'merchant'">
                <f7-list-item :title="tt('bankSync.merchantRules.empty')" v-if="!merchantRules.length"></f7-list-item>
                <f7-list-item link="#" :key="rule.id" v-for="rule in merchantRules"
                              :class="{ 'disabled-rule': !rule.enabled }"
                              :title="rule.description"
                              :subtitle="categoryDisplayName(rule.categoryId)"
                              :text="`MCC ${rule.mcc} · ${directionName(rule.direction)}`"
                              :after="rule.enabled ? '' : tt('Disabled')"
                              @click="openMerchantRuleActions(rule)"></f7-list-item>
            </f7-list>

            <template v-if="activeTab === 'accounts'">
                <f7-block-footer class="margin-top">{{ tt('bankSync.accounts.hint') }}</f7-block-footer>
                <f7-list strong inset dividers media-list class="margin-top-half">
                    <f7-list-item :title="tt('None')" v-if="!accountMappings.length"></f7-list-item>
                    <f7-list-item link="#" :key="mapping.source + mapping.bankAccountId" v-for="mapping in accountMappings"
                                  :title="mapping.name || shortBankAccountId(mapping.bankAccountId)"
                                  :subtitle="accountDisplayName(mapping.accountId)"
                                  :text="mapping.bankAccountId"
                                  @click="openAccountSheet(mapping)"></f7-list-item>
                </f7-list>
            </template>
        </template>

        <!-- new mcc rule -->
        <f7-sheet swipe-to-close swipe-handler=".swipe-handler" style="height: auto" :opened="showNewMccRule" @sheet:closed="showNewMccRule = false">
            <div class="swipe-handler"></div>
            <f7-page-content>
                <f7-block-title class="margin-top">{{ tt('bankSync.mccRules.add') }}</f7-block-title>
                <f7-list strong inset dividers class="margin-vertical-half">
                    <f7-list-input type="number" label="MCC" placeholder="5411" v-model:value="newMccFrom"></f7-list-input>
                    <f7-list-input type="number" :label="tt('bankSync.mccTo')" :placeholder="newMccFrom" v-model:value="newMccTo"></f7-list-input>
                    <f7-list-item :title="tt('Type')">
                        <template #after>
                            <f7-segmented strong>
                                <f7-button :active="newMccDirection === 'expense'" @click="setNewMccDirection('expense')">{{ tt('Expense') }}</f7-button>
                                <f7-button :active="newMccDirection === 'income'" @click="setNewMccDirection('income')">{{ tt('Income') }}</f7-button>
                            </f7-segmented>
                        </template>
                    </f7-list-item>
                    <f7-list-item link="#" no-chevron :header="tt('Category')" :title="categoryDisplayName(newMccCategoryId) || tt('Not set')"
                                  @click="openCategorySheet({ kind: 'new' })"></f7-list-item>
                </f7-list>
                <f7-block class="margin-vertical">
                    <f7-button large fill :class="{ 'disabled': submitting || !isNewMccRuleValid }" @click="addMccRule">{{ tt('Add') }}</f7-button>
                </f7-block>
            </f7-page-content>
        </f7-sheet>

        <tree-view-selection-sheet primary-key-field="id" primary-title-field="name"
                                   primary-icon-field="icon" primary-icon-type-field="iconType" primary-icon-type="category" primary-color-field="color"
                                   primary-hidden-field="hidden" primary-sub-items-field="subCategories"
                                   secondary-key-field="id" secondary-value-field="id" secondary-title-field="name"
                                   secondary-icon-field="icon" secondary-icon-type-field="iconType" secondary-icon-type="category" secondary-color-field="color"
                                   secondary-hidden-field="hidden"
                                   :enable-filter="true" :filter-placeholder="tt('Find category')" :filter-no-items-text="tt('No available category')"
                                   :items="categoriesForDirection(categoryTargetDirection)"
                                   v-model:show="showCategorySheet"
                                   :model-value="categoryTargetValue"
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
                                              :model-value="currentMapping ? currentMapping.accountId : ''"
                                              @update:model-value="onAccountSelected">
        </two-column-list-item-selection-sheet>

        <f7-actions close-by-outside-click close-on-escape :opened="showRuleActions" @actions:closed="showRuleActions = false">
            <f7-actions-group>
                <f7-actions-button @click="changeRuleCategory">{{ tt('bankSync.changeCategory') }}</f7-actions-button>
                <f7-actions-button @click="toggleRule">{{ currentRuleEnabled ? tt('Disable') : tt('Enable') }}</f7-actions-button>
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

import type {
    BankSyncDirection,
    BankSyncMccRuleInfoResponse,
    BankSyncMerchantRuleInfoResponse,
    BankSyncAccountMappingInfoResponse
} from '@/models/bank_sync.ts';

const props = defineProps<{
    f7router: Router.Router;
}>();

const { tt } = useI18n();
const { showToast } = useI18nUIComponents();
const {
    allVisibleCategorizedAccounts,
    loadReferenceData,
    categoriesForDirection,
    categoryDisplayName,
    accountDisplayName,
    directionName,
    mccRangeText,
    shortBankAccountId
} = useBankSyncPageBase();

const bankSyncStore = useBankSyncStore();

const activeTab = ref<'mcc' | 'merchant' | 'accounts'>('mcc');
const loading = ref<boolean>(true);
const submitting = ref<boolean>(false);
const mccRules = ref<BankSyncMccRuleInfoResponse[]>([]);
const merchantRules = ref<BankSyncMerchantRuleInfoResponse[]>([]);
const accountMappings = ref<BankSyncAccountMappingInfoResponse[]>([]);

type CategoryTarget = { kind: 'new' } | { kind: 'mcc', rule: BankSyncMccRuleInfoResponse } | { kind: 'merchant', rule: BankSyncMerchantRuleInfoResponse };
const categoryTarget = ref<CategoryTarget | null>(null);
const showCategorySheet = ref<boolean>(false);
const showAccountSheet = ref<boolean>(false);
const showRuleActions = ref<boolean>(false);
const currentMapping = ref<BankSyncAccountMappingInfoResponse | null>(null);
const currentMccRule = ref<BankSyncMccRuleInfoResponse | null>(null);
const currentMerchantRule = ref<BankSyncMerchantRuleInfoResponse | null>(null);

const showNewMccRule = ref<boolean>(false);
const newMccFrom = ref<string>('');
const newMccTo = ref<string>('');
const newMccDirection = ref<BankSyncDirection>('expense');
const newMccCategoryId = ref<string>('');

const categoryTargetDirection = computed<BankSyncDirection>(() => {
    const target = categoryTarget.value;

    if (!target || target.kind === 'new') {
        return newMccDirection.value;
    }

    return target.rule.direction;
});

const categoryTargetValue = computed<string>(() => {
    const target = categoryTarget.value;

    if (!target || target.kind === 'new') {
        return newMccCategoryId.value;
    }

    return target.rule.categoryId;
});

const currentRuleEnabled = computed<boolean>(() => currentMccRule.value ? currentMccRule.value.enabled : !!currentMerchantRule.value?.enabled);

const isNewMccRuleValid = computed<boolean>(() => {
    const from = parseInt(newMccFrom.value, 10);
    const to = newMccTo.value ? parseInt(newMccTo.value, 10) : from;

    return !isNaN(from) && !isNaN(to) && from >= 0 && to <= 9999 && from <= to && !!newMccCategoryId.value;
});

function reload(done?: () => void): void {
    loading.value = !done;

    Promise.all([
        loadReferenceData(!!done),
        bankSyncStore.loadMccRules(),
        bankSyncStore.loadMerchantRules(),
        bankSyncStore.loadAccountMappings()
    ]).then(([, loadedMccRules, loadedMerchantRules, loadedAccountMappings]) => {
        mccRules.value = loadedMccRules;
        merchantRules.value = loadedMerchantRules;
        accountMappings.value = loadedAccountMappings;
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

function run(action: () => Promise<unknown>): void {
    submitting.value = true;
    showLoading();

    action().then(result => {
        submitting.value = false;
        hideLoading();
        const queued = result && typeof result === 'object' && 'queued' in result ? (result as { queued: number }).queued : 0;
        showToast(queued > 0 ? tt('bankSync.queued', { count: queued }) : 'bankSync.saved');
        reload();
    }).catch(error => {
        submitting.value = false;
        hideLoading();

        if (!error.processed) {
            showToast(error.message || error);
        }
    });
}

function openNewMccRule(): void {
    newMccFrom.value = '';
    newMccTo.value = '';
    newMccCategoryId.value = '';
    showNewMccRule.value = true;
}

function setNewMccDirection(direction: BankSyncDirection): void {
    if (newMccDirection.value !== direction) {
        newMccDirection.value = direction;
        newMccCategoryId.value = ''; // a category of the other type is not valid any more
    }
}

function openCategorySheet(target: CategoryTarget): void {
    categoryTarget.value = target;
    showCategorySheet.value = true;
}

function onCategorySelected(value: unknown): void {
    const target = categoryTarget.value;
    const categoryId = String(value || '');

    if (!target || !categoryId || categoryId === '0') {
        return;
    }

    if (target.kind === 'new') {
        newMccCategoryId.value = categoryId;
    } else if (target.kind === 'mcc') {
        const rule = target.rule;
        run(() => bankSyncStore.modifyMccRule({ id: rule.id, categoryId, enabled: rule.enabled, note: rule.note }));
    } else {
        const rule = target.rule;
        run(() => bankSyncStore.modifyMerchantRule({ id: rule.id, categoryId, enabled: rule.enabled }));
    }
}

function addMccRule(): void {
    if (!isNewMccRuleValid.value) {
        return;
    }

    const mccFrom = parseInt(newMccFrom.value, 10);
    const mccTo = newMccTo.value ? parseInt(newMccTo.value, 10) : mccFrom;
    showNewMccRule.value = false;

    run(() => bankSyncStore.addMccRule({ mccFrom, mccTo, direction: newMccDirection.value, categoryId: newMccCategoryId.value }));
}

function openMccRuleActions(rule: BankSyncMccRuleInfoResponse): void {
    currentMccRule.value = rule;
    currentMerchantRule.value = null;
    showRuleActions.value = true;
}

function openMerchantRuleActions(rule: BankSyncMerchantRuleInfoResponse): void {
    currentMerchantRule.value = rule;
    currentMccRule.value = null;
    showRuleActions.value = true;
}

function changeRuleCategory(): void {
    showRuleActions.value = false;

    if (currentMccRule.value) {
        openCategorySheet({ kind: 'mcc', rule: currentMccRule.value });
    } else if (currentMerchantRule.value) {
        openCategorySheet({ kind: 'merchant', rule: currentMerchantRule.value });
    }
}

function toggleRule(): void {
    showRuleActions.value = false;
    const mccRule = currentMccRule.value;
    const merchantRule = currentMerchantRule.value;

    if (mccRule) {
        run(() => bankSyncStore.modifyMccRule({ id: mccRule.id, categoryId: mccRule.categoryId, enabled: !mccRule.enabled, note: mccRule.note }));
    } else if (merchantRule) {
        run(() => bankSyncStore.modifyMerchantRule({ id: merchantRule.id, categoryId: merchantRule.categoryId, enabled: !merchantRule.enabled }));
    }
}

function openAccountSheet(mapping: BankSyncAccountMappingInfoResponse): void {
    currentMapping.value = mapping;
    showAccountSheet.value = true;
}

function onAccountSelected(value: unknown): void {
    const mapping = currentMapping.value;
    const accountId = String(value || '');

    if (mapping && accountId && accountId !== '0' && accountId !== mapping.accountId) {
        run(() => bankSyncStore.saveAccountMapping({ source: mapping.source, bankAccountId: mapping.bankAccountId, accountId, name: mapping.name }));
    }
}

reload();

function goBack(): void {
    goBackToBankSyncParent(props.f7router, '/bank_sync');
}
</script>

<style>
.disabled-rule .item-title,
.disabled-rule .item-subtitle {
    opacity: 0.5;
}
</style>
