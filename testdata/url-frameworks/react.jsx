import React from 'react';
import {createRoot} from 'react-dom/client';
import {createBrowserRouter, RouterProvider, Link, Outlet} from 'react-router-dom';

const router = createBrowserRouter([{
  path: '/react', element: <main><Link to="/react/child">Lazy child</Link><Outlet/></main>,
  children: [{path: 'child', lazy: () => import('./react-child.jsx')}]
}]);
createRoot(document.getElementById('app')).render(<RouterProvider router={router}/>);
