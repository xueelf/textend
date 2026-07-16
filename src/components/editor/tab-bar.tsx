import { useEditor } from '@/hooks';

export function TabBar() {
  const { activeTabId, tabs, switchTab } = useEditor();

  return (
    <div class="tab-bar">
      {tabs.value.map(tab => (
        <button
          key={tab.id}
          class={`tab-bar__item${tab.id === activeTabId.value ? ' tab-bar__item--active' : ''}`}
          type="button"
          onClick={() => switchTab(tab.id)}
        >
          {tab.isModified && <span class="tab-bar__modified" />}
          <span class="tab-bar__title">{tab.name}</span>
        </button>
      ))}
    </div>
  );
}
