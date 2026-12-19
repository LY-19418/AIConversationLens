import { Link } from 'react-router-dom';
import { EmptyState } from '../../components/common/States';
import { SearchIcon } from '../../components/common/Icons';

export default function NotFound() {
  return (
    <div className="page page-not-found">
      <EmptyState
        icon={<SearchIcon size={40} />}
        title="这个页面不存在。"
        description="地址可能有误，回到问题索引继续浏览。"
        action={
          <Link className="btn btn-primary" to="/">
            回到问题索引
          </Link>
        }
      />
    </div>
  );
}
