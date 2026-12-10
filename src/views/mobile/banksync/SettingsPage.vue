<template>
    <f7-page>
        <f7-navbar>
            <f7-nav-left><f7-link icon="icon-back" class="icon-only" :aria-label="tt('Back')" @click="goBack"></f7-link></f7-nav-left>
            <f7-nav-title :title="tt('bankSync.settingsTitle')"></f7-nav-title>
        </f7-navbar>

        <f7-block-title class="margin-top">{{ tt('bankSync.mode.title') }}</f7-block-title>
        <f7-list strong inset dividers media-list class="margin-vertical-half" :class="{ 'skeleton-text': loading }">
            <f7-list-item radio radio-icon="end"
                          :key="mode.value" v-for="mode in mappingModes"
                          :title="mode.name" :text="mode.description"
                          :value="mode.value"
                          :checked="settings ? settings.mappingMode === mode.value : false"
                          :class="{ 'disabled': loading || submitting }"
                          @change="saveMode(mode.value)"></f7-list-item>
        </f7-list>

        <f7-block-title>{{ tt('bankSync.webhook.title') }}</f7-block-title>
        <template v-if="settings && settings.webhookUrl">
            <f7-list strong inset dividers class="margin-vertical-half">
                <f7-list-item link="#" no-chevron :header="tt('bankSync.webhook.url')" :title="settings.webhookUrl" @click="copyWebhookUrl">
                    <template #after>
                        <f7-icon f7="doc_on_doc"></f7-icon>
                    </template>
                </f7-list-item>
                <f7-list-item :header="tt('Status')"
                              :title="settings.monoWebhookRegisteredTime ? tt('bankSync.webhook.registeredAt', { time: formatTime(settings.monoWebhookRegisteredTime) }) : tt('bankSync.webhook.notRegistered')"></f7-list-item>
                <f7-list-input type="password" autocomplete="off" clear-button
                               :label="tt('bankSync.webhook.monoToken')"
                               :info="tt('bankSync.webhook.monoTokenHint')"
                               v-model:value="monoToken"></f7-list-input>
            </f7-list>
            <f7-block class="margin-vertical-half">
                <f7-button large fill :class="{ 'disabled': submitting || !monoToken.trim() }" @click="registerWebhook">{{ tt('bankSync.webhook.register') }}</f7-button>
            </f7-block>
        </template>
        <f7-list strong inset class="margin-vertical-half" v-else-if="settings">
            <f7-list-item :title="tt('bankSync.webhook.notConfigured')"></f7-list-item>
        </f7-list>
    </f7-page>
</template>

<script setup lang="ts">
import { ref } from 'vue';

import type { Router } from 'framework7/types';

import { useI18n } from '@/locales/helpers.ts';
import { useI18nUIComponents, showLoading, hideLoading } from '@/lib/ui/mobile.ts';
import { useBankSyncPageBase, goBackToBankSyncParent } from '@/views/base/banksync/BankSyncPageBase.ts';
import { useBankSyncStore } from '@/stores/bankSync.ts';

import type { BankSyncMappingMode, BankSyncSettingsResponse } from '@/models/bank_sync.ts';

import { copyTextToClipboard } from '@/lib/ui/common.ts';

const props = defineProps<{
    f7router: Router.Router;
}>();

const { tt } = useI18n();
const { showToast } = useI18nUIComponents();
const { mappingModes, formatTime } = useBankSyncPageBase();

const bankSyncStore = useBankSyncStore();

const loading = ref<boolean>(true);
const submitting = ref<boolean>(false);
const settings = ref<BankSyncSettingsResponse | null>(null);
const monoToken = ref<string>('');

function handleError(error: { processed?: boolean, message?: string }): void {
    if (!error.processed) {
        showToast(error.message || String(error));
    }
}

function apply(request: Promise<BankSyncSettingsResponse>, successMessage: string): void {
    submitting.value = true;
    showLoading();

    request.then(result => {
        settings.value = result;
        submitting.value = false;
        hideLoading();
        showToast(successMessage);
    }).catch(error => {
        submitting.value = false;
        hideLoading();
        handleError(error);
    });
}

function saveMode(mode: BankSyncMappingMode): void {
    if (settings.value && settings.value.mappingMode !== mode) {
        apply(bankSyncStore.updateMappingMode(mode), 'bankSync.saved');
    }
}

function registerWebhook(): void {
    const token = monoToken.value.trim();
    monoToken.value = ''; // never keep the token around
    apply(bankSyncStore.registerMonoWebhook(token), 'bankSync.webhook.registered');
}

function copyWebhookUrl(): void {
    if (settings.value && settings.value.webhookUrl) {
        copyTextToClipboard(settings.value.webhookUrl);
        showToast('bankSync.webhook.copied');
    }
}

bankSyncStore.loadSettings().then(result => {
    settings.value = result;
    loading.value = false;
}).catch(error => {
    loading.value = false;
    handleError(error);
});

function goBack(): void {
    goBackToBankSyncParent(props.f7router, '/bank_sync');
}
</script>
