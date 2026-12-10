<template>
    <f7-list strong inset dividers media-list class="no-margin-top margin-bottom bank-sync-pending-card" v-if="visible">
        <f7-list-item link="#" :title="tt('bankSync.overview.title')" :subtitle="summary.main" :text="summary.details" @click="open">
            <template #media>
                <f7-icon f7="building_columns" color="primary"></f7-icon>
            </template>
            <template #after>
                <f7-badge color="primary">{{ bankSyncStore.totalPendingCount }}</f7-badge>
            </template>
        </f7-list-item>
    </f7-list>
</template>

<script setup lang="ts">
// fork: bank sync, home page block shown only while bank transactions wait for the user
import { computed } from 'vue';
import type { Router } from 'framework7/types';

import { useI18n } from '@/locales/helpers.ts';
import { useBankSyncPageBase } from '@/views/base/banksync/BankSyncPageBase.ts';
import { useBankSyncStore } from '@/stores/bankSync.ts';

const props = defineProps<{
    f7router: Router.Router;
}>();

const { tt } = useI18n();
const { pendingSummary } = useBankSyncPageBase();
const bankSyncStore = useBankSyncStore();

const visible = computed<boolean>(() => bankSyncStore.enabled && bankSyncStore.totalPendingCount > 0);
const summary = computed(() => pendingSummary(bankSyncStore.pendingCount));

function open(): void {
    props.f7router.navigate('/bank_sync');
}
</script>
